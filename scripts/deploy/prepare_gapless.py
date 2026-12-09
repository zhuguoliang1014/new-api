#!/usr/bin/env python3
"""Prepare a fixed-version proxy without switching any production ingress.

Default is read-only. --stage creates a proxy that routes only its new loopback
port to the existing app; it does not change Nginx, channel URLs or deployment
mode. A reviewed ingress cutover is a separate operational step.
"""
import argparse
import json
import os
import time
from pathlib import Path

from kamal_deploy import PROXY_IMAGE, command, deploy_arguments, inspect


def prepare(project, service, schema, stage=False):
    expected = {'new-api': ('/root/new-api', 3000, 15001, '/api/status'),
                'sub2api': ('/opt/sub2api', 8080, 15089, '/health')}
    path, backend_port, port, health = expected[service]
    if str(Path(project).resolve()) != path:
        raise ValueError('Unexpected production project path')
    if not __import__('re').fullmatch('[0-9a-f]{64}', schema):
        raise ValueError('Expected a reviewed schema fingerprint')
    app = inspect('container', service)
    if app['State'].get('Health', {}).get('Status') != 'healthy':
        raise ValueError('Original application is not healthy')
    networks = sorted(app['NetworkSettings']['Networks'])
    name = service + '-router'
    document = {'enabled': False, 'service': service, 'proxy_container': name,
                'probe_origin': f'http://127.0.0.1:{port}', 'drain_seconds': 3600,
                'maintenance_container': service, 'legacy_ingress_drained': False,
                'multi_instance_reviewed': False, 'baseline_image_id': app['Image'],
                'schema_baseline': schema, 'schema_reviews': {},
                'pool_limits': {'max_open': 24, 'max_idle': 8, 'redis_pool': 128, 'redis_min_idle': 16}}
    unresolved = json.loads(command('docker', 'compose', '-f', str(Path(project) / 'docker-compose.yml'),
                                    'config', '--format', 'json', '--no-env-resolution'))
    document['extra_config_files'] = [entry['path'] if isinstance(entry, dict) else entry
                                      for entry in unresolved['services'][service].get('env_file', [])]
    plan = {'proxy_image': PROXY_IMAGE, 'proxy_container': name,
            'probe_origin': document['probe_origin'], 'networks': networks,
            'initial_target': f'{service}:{backend_port}',
            'deployment_enabled': False, 'ingress_changed': False}
    if not stage:
        return plan
    config = Path(project) / '.gapless.prepared.json'
    if config.exists():
        raise ValueError('Refusing to overwrite an existing gapless configuration')
    command('docker', 'pull', PROXY_IMAGE, timeout=300)
    # Named volume gets the image's original state-directory permissions.
    volume = service + '-router-state'
    command('docker', 'volume', 'create', volume)
    command('docker', 'run', '-d', '--name', name, '--restart', 'unless-stopped',
            '--network', networks[0], '-p', f'127.0.0.1:{port}:8080',
            '-v', volume + ':/home/kamal-proxy/.config/kamal-proxy',
            '--health-cmd', 'kamal-proxy list --json >/dev/null', '--health-interval', '10s',
            PROXY_IMAGE, 'kamal-proxy', 'run', '--http-port', '8080', '--https-port', '8443',
            '--request-body-timeout', '3600s')
    for network in networks[1:]:
        command('docker', 'network', 'connect', network, name)
    # No production-facing port, network alias or caller URL is changed.
    deadline = time.monotonic() + 15
    while True:
        try:
            command('docker', 'exec', name, 'kamal-proxy', 'list', '--json')
            break
        except Exception:
            if time.monotonic() > deadline:
                raise
            time.sleep(.25)
    command('docker', 'exec', name, *deploy_arguments(service, plan['initial_target'], health, 3600), timeout=180)
    if service == 'new-api':
        proxy = inspect('container', name)
        document['trusted_proxy_ips'] = sorted(v['IPAddress'] for v in proxy['NetworkSettings']['Networks'].values() if v.get('IPAddress'))
    temporary = config.with_suffix('.prepare.tmp')
    temporary.write_text(json.dumps(document, indent=2) + '\n')
    temporary.chmod(0o600)
    temporary.replace(config)
    return plan


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--service', choices=['new-api', 'sub2api'], required=True)
    parser.add_argument('--project', required=True)
    parser.add_argument('--schema', required=True)
    parser.add_argument('--stage', action='store_true')
    args = parser.parse_args()
    os.umask(0o077)
    print(json.dumps(prepare(args.project, args.service, args.schema, args.stage), indent=2))

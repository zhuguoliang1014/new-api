"""Small Docker deployment adapter; routing/draining belongs to kamal-proxy.

Vendored in new-api and sub2api so either repository deploys alone.
No proxy reimplementation, database restore, forced stop, or business API calls.
"""
import copy
import hashlib
import ipaddress
import json
from pathlib import Path
import re
import subprocess
import time
import urllib.request

PROXY_IMAGE = 'basecamp/kamal-proxy@sha256:8548fb21b6bd7297f64f8d4d618e0c138f00f61cd705acb2a59e2df74519889f'
SCHEMA_LABEL = 'io.aiproxy.schema'
MANAGED_LABEL = 'io.aiproxy.gapless.service'


class GaplessError(RuntimeError):
    pass


def command(*args, timeout=180):
    result = subprocess.run(args, capture_output=True, text=True, timeout=timeout)
    if result.returncode:
        # Docker errors can echo environment/configuration values.
        raise GaplessError(f'{args[0]} failed with exit {result.returncode}')
    return result.stdout


def inspect(kind, reference):
    return json.loads(command('docker', kind, 'inspect', reference))[0]


def render_candidate(resolved, service, container, image):
    """Keep the application's exact environment/storage, remove ingress identity."""
    app = copy.deepcopy(resolved['services'][service])
    # Reject cases that cannot be safely duplicated instead of silently changing
    # their network, secrets, storage or resource semantics.
    for field in ('network_mode', 'pid', 'ipc', 'volumes_from', 'links', 'build', 'develop'):
        if app.get(field):
            raise GaplessError(f'Unsupported shared-instance option: {field}')
    app['image'] = image
    app['container_name'] = container
    app['pull_policy'] = 'never'
    app['stop_grace_period'] = '180s'
    app.pop('ports', None)
    app.pop('depends_on', None)
    app.pop('profiles', None)
    app.pop('hostname', None)
    networks = app.get('networks')
    if not isinstance(networks, dict) or not networks:
        raise GaplessError('Explicit existing Docker networks are required')
    for name, options in list(networks.items()):
        # The singleton keeps its reviewed static address. Replicas get their
        # own Docker-assigned addresses on the exact same existing networks.
        networks[name] = {k: v for k, v in (options or {}).items()
                          if k not in ('aliases', 'ipv4_address', 'ipv6_address', 'mac_address')}
    labels = app.setdefault('labels', {})
    if not isinstance(labels, dict):
        raise GaplessError('Expected normalized Compose labels')
    labels[MANAGED_LABEL] = service
    document = {'services': {container: app}, 'networks': {}}
    for name in networks:
        actual = resolved.get('networks', {}).get(name, {}).get('name')
        if not actual:
            raise GaplessError('Missing resolved external network name')
        document['networks'][name] = {'name': actual, 'external': True}
    # Named data volumes must stay external with the original resolved name.
    for volume in app.get('volumes', []):
        if volume.get('type') != 'volume':
            continue
        name = volume.get('source')
        actual = resolved.get('volumes', {}).get(name, {}).get('name')
        if not actual:
            raise GaplessError('Anonymous or unresolved data volume is unsafe')
        document.setdefault('volumes', {})[name] = {'name': actual, 'external': True}
    for section in ('secrets', 'configs'):
        if app.get(section):
            document[section] = copy.deepcopy(resolved.get(section, {}))
    return document


def deploy_arguments(service, target, health, drain_seconds):
    if service not in ('new-api', 'sub2api'):
        raise GaplessError('Unexpected service')
    if not re.fullmatch(r'[a-z0-9][a-z0-9_.-]*:[0-9]{1,5}', target):
        raise GaplessError('Invalid internal target')
    if not 60 <= drain_seconds <= 86400:
        raise GaplessError('Drain window must be explicit and between 1m and 24h')
    return ['kamal-proxy', 'deploy', service, '--target', target,
            '--health-check-path', health, '--health-check-interval', '1s',
            '--health-check-timeout', '5s', '--deploy-timeout', '120s',
            '--drain-timeout', f'{drain_seconds}s', '--target-timeout', '3600s',
            '--buffer-requests=false', '--buffer-responses=false', '--forward-headers=true']


class GaplessRelease:
    def __init__(self, project, service, reference, revision, run_id, recovery):
        self.project, self.service = Path(project), service
        self.reference, self.revision, self.run_id = reference, revision, run_id
        self.recovery = Path(recovery)
        self.config_path = self.project / '.gapless.json'
        self.config = json.loads(self.config_path.read_text())
        required = {'new-api': (3000, '/api/status'), 'sub2api': (8080, '/health')}
        if service not in required:
            raise GaplessError('Unexpected application')
        self.port, self.health = required[service]
        if self.config.get('service') != service or self.config.get('enabled') is not True:
            raise GaplessError('Gapless ingress is not installed')
        if self.config.get('proxy_container') != service + '-router':
            raise GaplessError('Unexpected proxy container')
        self.proxy = self.config['proxy_container']
        self.drain = self.config.get('drain_seconds', 3600)
        deploy_arguments(service, 'validation:1', self.health, self.drain)
        if not re.fullmatch(r'[0-9]+-[0-9]+', run_id):
            raise GaplessError('Invalid release identity')
        if not re.fullmatch(r'[0-9a-f]{40}', revision):
            raise GaplessError('Invalid Git revision')
        if not re.fullmatch(r'ghcr\.io/zhuguoliang1014/' + re.escape(service) + r'@sha256:[0-9a-f]{64}', reference):
            raise GaplessError('Expected the configured repository immutable image')
        self.container = service + '-release-' + run_id
        self.target = self.container + ':' + str(self.port)
        self.journal = self.project / '.gapless-pending.json'
        self.selected = False

    def targets(self):
        routes = json.loads(command('docker', 'exec', self.proxy, 'kamal-proxy', 'list', '--json'))
        route = routes.get(self.service)
        if not route or route.get('state') != 'running' or len(route.get('targets', [])) != 1:
            raise GaplessError('Expected one healthy active proxy target')
        return route['targets'][0]

    def verify_initial(self):
        if self.recovery.exists():
            raise GaplessError('Recovery data already exists for this run/attempt')
        if self.journal.exists():
            raise GaplessError('An unfinished release requires reconciliation; preserving all instances')
        proxy = inspect('container', self.proxy)
        proxy_image = inspect('image', PROXY_IMAGE)
        if proxy['Image'] != proxy_image['Id']:
            raise GaplessError('Unexpected proxy version')
        if self.config.get('maintenance_container') != self.service:
            raise GaplessError('A dedicated stable maintenance instance is required')
        if self.config.get('legacy_ingress_drained') is not True:
            raise GaplessError('The original direct ingress must be drained before adoption')
        maintenance = inspect('container', self.service)
        if not maintenance['State']['Running']:
            raise GaplessError('Maintenance instance is not running')
        maintenance_env = dict(x.split('=', 1) for x in maintenance['Config'].get('Env', []) if '=' in x)
        if self.service == 'sub2api' and maintenance_env.get('BACKGROUND_JOBS_ENABLED') == 'false':
            raise GaplessError('The maintenance instance must own background jobs')
        if self.service == 'new-api' and maintenance_env.get('NODE_TYPE', 'master') == 'slave':
            raise GaplessError('Expected the dedicated maintenance master')
        if self.service == 'new-api':
            actual_ips = sorted(v['IPAddress'] for v in proxy['NetworkSettings']['Networks'].values() if v.get('IPAddress'))
            if actual_ips != sorted(self.config.get('trusted_proxy_ips', [])):
                raise GaplessError('Proxy addresses changed; update the narrow trusted-proxy policy first')
        self.previous = self.targets()
        old_container = self.previous.rsplit(':', 1)[0]
        self.old_info = inspect('container', old_container)
        old_labels = inspect('image', self.old_info['Image']).get('Config', {}).get('Labels', {}) or {}
        image = inspect('image', self.reference)
        labels = image.get('Config', {}).get('Labels', {}) or {}
        if labels.get('org.opencontainers.image.revision') != self.revision:
            raise GaplessError('Candidate image revision mismatch')
        baseline = old_labels.get(SCHEMA_LABEL)
        if not baseline:
            if self.config.get('baseline_image_id') != self.old_info['Image']:
                raise GaplessError('Unlabelled runtime differs from the reviewed schema baseline')
            baseline = self.config.get('schema_baseline')
        candidate_schema = labels.get(SCHEMA_LABEL)
        reviewed_schema = self.config.get('schema_reviews', {}).get(self.revision)
        if not candidate_schema:
            raise GaplessError('Candidate image lacks a schema fingerprint')
        if baseline != candidate_schema and reviewed_schema != candidate_schema:
            self.verify_schema_change(old_labels, labels)
        if self.config.get('multi_instance_reviewed') is not True:
            raise GaplessError('Background tasks/shared configuration review is required')
        if self.service == 'sub2api':
            runtime = command('docker', 'exec', old_container, 'sha256sum', '/app/sub2api').split()[0]
            pristine = command('docker', 'run', '--rm', '--read-only', '--network', 'none',
                               '--entrypoint', 'sha256sum', self.old_info['Image'], '/app/sub2api').split()[0]
            if runtime != pristine:
                raise GaplessError('Sub2API self-updated its binary; reconcile actual source/schema before overlap')
        running = command('docker', 'ps', '--filter', 'label=' + MANAGED_LABEL + '=' + self.service,
                          '--format', '{{.Names}}').splitlines()
        if set(running) - {old_container}:
            raise GaplessError('A previous web instance is still cleaning up; preserve it before another release')
        pool = self.pool_environment()
        maximum = int(pool.get('SQL_MAX_OPEN_CONNS', pool.get('DATABASE_MAX_OPEN_CONNS')))
        database, user = ('postgres', 'root') if self.service == 'new-api' else ('sub2api-postgres', 'sub2api')
        query = "select current_setting('max_connections')::int, (select count(*) from pg_stat_activity);"
        capacity, used = map(int, command('docker', 'exec', database, 'psql', '-X', '-qAt',
                                         '-U', user, '-d', self.service, '-c', query).strip().split('|'))
        if maximum * 3 + 16 > capacity or used + maximum + 16 > capacity:
            raise GaplessError('Insufficient PostgreSQL headroom for the overlapping instances')
        self.fingerprints = self.fingerprint()

    def verify_schema_change(self, old_labels, labels):
        raise GaplessError('Database/schema change requires review before overlap')

    def prepare_schema(self):
        """Optional application-specific expansion after the verified backup."""

    def fingerprint(self):
        paths = [self.project / 'docker-compose.yml', self.project / '.env',
                 self.project / 'data/config.yaml', self.config_path]
        extra = [Path(p) for p in self.config.get('extra_config_files', [])]
        if any(not p.is_absolute() for p in extra):
            raise GaplessError('External environment files must use absolute reviewed paths')
        paths.extend(extra)
        return {str(p): hashlib.sha256(p.read_bytes()).hexdigest() if p.is_file() else None for p in paths}

    def guard(self):
        if self.fingerprint() != self.fingerprints:
            raise GaplessError('Application configuration changed concurrently; preserving instances')

    def pool_environment(self):
        limits = self.config.get('pool_limits', {})
        maximum, idle = limits.get('max_open'), limits.get('max_idle')
        if type(maximum) is not int or type(idle) is not int or not 1 <= idle <= maximum <= 30:
            raise GaplessError('A reviewed per-instance PostgreSQL connection budget is required')
        if self.service == 'new-api':
            return {'SQL_MAX_OPEN_CONNS': str(maximum), 'SQL_MAX_IDLE_CONNS': str(idle)}
        pool, minimum = limits.get('redis_pool'), limits.get('redis_min_idle')
        if type(pool) is not int or type(minimum) is not int or not 0 <= minimum <= pool <= 512:
            raise GaplessError('A reviewed per-instance Redis connection budget is required')
        return {'DATABASE_MAX_OPEN_CONNS': str(maximum), 'DATABASE_MAX_IDLE_CONNS': str(idle),
                'REDIS_POOL_SIZE': str(pool), 'REDIS_MIN_IDLE_CONNS': str(minimum)}

    def create(self):
        resolved = json.loads(command('docker', 'compose', '--project-directory', str(self.project),
                                     '-f', str(self.project / 'docker-compose.yml'), 'config', '--format', 'json'))
        document = render_candidate(resolved, self.service, self.container, self.reference)
        active_env = dict(x.split('=', 1) for x in self.old_info['Config'].get('Env', []) if '=' in x)
        candidate_env = document['services'][self.container].get('environment', {})
        # Web-only instances share data and credentials; uncoordinated singleton
        # jobs remain in the original maintenance instance outside user ingress.
        role = {'NODE_TYPE': 'slave', 'NODE_NAME': self.container} if self.service == 'new-api' else {'BACKGROUND_JOBS_ENABLED': 'false'}
        if self.service == 'new-api':
            trusted = self.config.get('trusted_proxy_ips', [])
            if not trusted:
                raise GaplessError('The new proxy IPs must be explicitly reviewed')
            for value in trusted:
                address = ipaddress.ip_address(value)
                if not address.is_private or address.is_unspecified or address.is_multicast:
                    raise GaplessError('Only explicit private proxy IPs may be added')
            original = candidate_env.get('TRUSTED_PROXIES', '')
            if not original or original.strip().lower() == 'none':
                raise GaplessError('Forwarded-client-IP policy must be reviewed before adoption')
            role['TRUSTED_PROXIES'] = ','.join(dict.fromkeys(original.split(',') + trusted))
        role.update(self.pool_environment())
        for name, value in candidate_env.items():
            if name in role:
                continue
            if value is not None and str(value) != active_env.get(name):
                raise GaplessError('Shared instance setting changed: ' + name)
        candidate_env.update(role)
        filename = self.recovery / 'gapless-candidate.json'
        filename.write_text(json.dumps(document))
        filename.chmod(0o600)
        self.compose_args = ['docker', 'compose', '--project-directory', str(self.project), '-p',
                             self.service + '-releases', '-f', str(filename)]
        command(*self.compose_args, 'config', '--quiet')
        command(*self.compose_args, 'up', '-d', '--no-deps', '--pull', 'never', self.container)

    def verify_candidate(self):
        expected = inspect('image', self.reference)['Id']
        deadline = time.monotonic() + 150
        while time.monotonic() < deadline:
            candidate = inspect('container', self.container)
            if candidate['Image'] != expected:
                raise GaplessError('Wrong candidate runtime image')
            if candidate['State']['Status'] in ('dead', 'exited'):
                raise GaplessError('Candidate exited')
            status = candidate['State'].get('Health', {}).get('Status')
            if status == 'healthy':
                return
            time.sleep(2)
        raise GaplessError('Candidate did not become healthy')

    def switch(self, target):
        started = time.monotonic()
        command('docker', 'exec', self.proxy,
                *deploy_arguments(self.service, target, self.health, self.drain), timeout=self.drain + 180)
        if time.monotonic() - started >= self.drain:
            raise GaplessError('Drain deadline may have cancelled a request; preserving both containers for inspection')
        if self.targets() != target:
            raise GaplessError('Proxy active target did not match the selected instance')

    def verify_ingress(self):
        origin = self.config.get('probe_origin')
        if not re.fullmatch(r'http://127\.0\.0\.1:[0-9]{1,5}', origin or ''):
            raise GaplessError('Only loopback HTTP verification is allowed')
        with urllib.request.urlopen(origin + self.health, timeout=15) as response:
            payload = json.load(response)
            if self.service == 'new-api':
                valid = payload.get('success') is True and self.revision[:12] in payload.get('data', {}).get('version', '')
            else:
                valid = payload.get('status') == 'ok'
            if response.status != 200 or not valid:
                raise GaplessError('Public ingress health/version check failed')
        if self.service == 'sub2api':
            version = command('docker', 'exec', self.container, '/app/sub2api', '-version')
            if self.revision not in version:
                raise GaplessError('Candidate binary commit mismatch')
        with urllib.request.urlopen(origin + '/', timeout=15) as response:
            if response.status != 200 or b'<html' not in response.read(1024 * 1024).lower():
                raise GaplessError('Frontend probe failed')

    def retire(self, target):
        name = target.rsplit(':', 1)[0]
        info = inspect('container', name)
        # First adoption may have long direct requests from the old ingress.
        # Never automatically stop that legacy instance.
        if name == self.config.get('maintenance_container'):
            return 'dedicated maintenance instance retained outside user ingress'
        if info.get('Config', {}).get('Labels', {}).get(MANAGED_LABEL) != self.service:
            return 'legacy instance retained for audited one-time cleanup'
        if self.service == 'new-api':
            env = dict(x.split('=', 1) for x in info.get('Config', {}).get('Env', []) if '=' in x)
            if env.get('BATCH_UPDATE_ENABLED') == 'true':
                interval = int(env.get('BATCH_UPDATE_INTERVAL', '5'))
                if not 1 <= interval <= 300:
                    return 'unexpected batch interval; retained without stopping'
                # No new HTTP reaches this instance. Allow pending accounting
                # batches two full cycles plus completion margin before SIGTERM.
                time.sleep(2 * interval + 10)
        command('docker', 'kill', '--signal', 'SIGTERM', name)
        # Avoid docker stop's SIGKILL deadline: background usage flushing must
        # finish. A slow cleanup leaves the process available for inspection.
        deadline = time.monotonic() + 120
        while time.monotonic() < deadline:
            state = inspect('container', name)['State']
            if not state['Running']:
                if state.get('ExitCode') != 0:
                    return 'exited with error; retained for investigation'
                return 'drained and exited; rollback container retained'
            time.sleep(2)
        return 'cleanup still running; retained without forced termination'

    def update_maintenance(self):
        """No user traffic reaches this original service after ingress adoption.

        Recreate only this singleton, never two masters at once. The previous
        runtime image is preserved independently of the Compose image tag.
        """
        if self.targets() != self.target:
            raise GaplessError('Refusing to change maintenance before traffic switched')
        previous = inspect('container', self.service)
        rollback = self.service + '-maintenance-rollback:' + self.run_id
        command('docker', 'commit', '--no-pause', self.service, rollback, timeout=300)
        source = (self.project / 'docker-compose.yml').read_bytes()
        resolved = json.loads(command('docker', 'compose', '-f', str(self.project / 'docker-compose.yml'), 'config', '--format', 'json'))
        rollback_doc = copy.deepcopy(resolved)
        rollback_doc['services'][self.service]['image'] = rollback
        prior_env = dict(x.split('=', 1) for x in previous['Config'].get('Env', []) if '=' in x)
        for key in self.pool_environment():
            if key in prior_env:
                rollback_doc['services'][self.service].setdefault('environment', {})[key] = prior_env[key]
        rollback_file = self.recovery / 'maintenance-rollback.json'
        rollback_file.write_text(json.dumps(rollback_doc))
        rollback_file.chmod(0o600)
        maintenance = copy.deepcopy(resolved)
        maintenance['services'][self.service].setdefault('environment', {}).update(self.pool_environment())
        maintenance_file = self.recovery / 'maintenance-candidate.json'
        maintenance_file.write_text(json.dumps(maintenance))
        maintenance_file.chmod(0o600)
        # This service has retained its published port only for maintenance
        # health checks; all public and cross-service request ingress uses proxy.
        try:
            command('docker', 'compose', '--project-directory', str(self.project), '-f', str(maintenance_file), 'up',
                    '-d', '--no-deps', '--force-recreate', '--pull', 'never', self.service)
            self.wait_maintenance(inspect('image', self.reference)['Id'])
        except Exception:
            if (self.project / 'docker-compose.yml').read_bytes() != source:
                raise GaplessError('Maintenance config changed; preserving containers')
            command('docker', 'compose', '--project-directory', str(self.project), '-f', str(rollback_file),
                    'up', '-d', '--no-deps', '--force-recreate', '--pull', 'never', self.service)
            self.wait_maintenance(inspect('image', rollback)['Id'])
            raise
        return previous['Image']

    def wait_maintenance(self, expected):
        deadline = time.monotonic() + 150
        while time.monotonic() < deadline:
            info = inspect('container', self.service)
            if info['Image'] != expected:
                raise GaplessError('Unexpected maintenance image')
            if info['State'].get('Health', {}).get('Status') == 'healthy':
                return
            if info['State']['Status'] in ('exited', 'dead'):
                raise GaplessError('Maintenance instance failed')
            time.sleep(2)
        raise GaplessError('Maintenance health timeout')

    def rollback_selected(self):
        # Caller first restores its original desired config. A journal remains
        # if restoration or proxy draining cannot be confirmed.
        self.guard()
        if self.targets() != self.target:
            raise GaplessError('Proxy changed concurrently; preserving both targets')
        self.switch(self.previous)
        self.retire(self.target)
        self.journal.unlink()

    def deploy(self, backup):
        self.verify_initial()
        backup()
        self.guard()
        self.prepare_schema()
        self.create()
        try:
            self.verify_candidate()
            self.guard()
            if self.targets() != self.previous:
                raise GaplessError('Proxy was switched by another operation')
            journal = {'previous': self.previous, 'candidate': self.target, 'revision': self.revision,
                       'recovery': str(self.recovery), 'phase': 'switching'}
            self.journal.write_text(json.dumps(journal))
            self.journal.chmod(0o600)
            self.switch(self.target)
            self.selected = True
            self.verify_ingress()
            self.guard()
        except Exception:
            # Determine the real route after a timeout/disconnect instead of
            # guessing whether the proxy switched. Never stop either instance
            # when a switch command's drain completion is uncertain.
            current = self.targets()
            if current == self.target and self.selected:
                self.guard()
                self.switch(self.previous)
                self.journal.unlink(missing_ok=True)
                self.retire(self.target)
            elif current == self.previous and not self.journal.exists():
                self.retire(self.target)
            raise
        journal['phase'] = 'verified'
        self.journal.write_text(json.dumps(journal))
        return {'active_container': self.container, 'previous_target': self.previous,
                'proxy': self.proxy, 'drain_seconds': self.drain,
                'old_instance': 'retained until the release receipt is durably saved'}

    def complete(self):
        # Called only after the adapter persisted the selected image and run
        # order. An interrupted receipt write must leave the recovery journal.
        if self.targets() != self.target:
            raise GaplessError('Active target changed before release finalization')
        status = self.retire(self.previous)
        self.journal.unlink()
        return status

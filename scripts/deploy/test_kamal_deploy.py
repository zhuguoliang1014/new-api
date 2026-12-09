"""Deployment adapter boundaries; HTTP draining is tested against real proxy."""
import copy
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from kamal_deploy import GaplessError, GaplessRelease, MANAGED_LABEL, PROXY_IMAGE, SCHEMA_LABEL, deploy_arguments, render_candidate
from schema_fingerprint import fingerprint


REFERENCE = 'ghcr.io/zhuguoliang1014/sub2api@sha256:' + 'b' * 64
REVISION = 'a' * 40


class FakeRelease(GaplessRelease):
    def __init__(self, directory):
        root = Path(directory)
        self.events = []
        self.route = 'old:8080'
        self.failed_verify = False
        self.uncertain_switch = False
        self.concurrent_edit = False
        config = {'enabled': True, 'service': 'sub2api', 'proxy_container': 'sub2api-router',
                  'probe_origin': 'http://127.0.0.1:15089', 'drain_seconds': 3600,
                  'pool_limits': {'max_open': 24, 'max_idle': 8, 'redis_pool': 128, 'redis_min_idle': 16}}
        (root / '.gapless.json').write_text(json.dumps(config))
        (root / 'docker-compose.yml').write_text('untouched production config')
        super().__init__(root, 'sub2api', REFERENCE, REVISION, '123-1', root / 'recovery')

    def verify_initial(self):
        if self.journal.exists():
            raise GaplessError('pending')
        self.previous = self.route
        self.fingerprints = self.fingerprint()

    def targets(self):
        return self.route

    def create(self):
        self.events.append('create-new')

    def verify_candidate(self):
        self.events.append('candidate-health')

    def switch(self, target):
        self.events.append('switch:' + target)
        self.route = target
        if self.uncertain_switch and target == self.target:
            raise GaplessError('drain completion unknown')

    def verify_ingress(self):
        self.events.append('ingress-health')
        if self.concurrent_edit:
            (self.project / '.env').write_text('operator edit')
            raise GaplessError('operator edit')
        if self.failed_verify:
            raise GaplessError('bad ingress')

    def retire(self, target):
        self.events.append('retire:' + target)
        return 'drained'


class GaplessDeploymentTests(unittest.TestCase):
    def test_replica_preserves_credentials_storage_and_limits_without_owning_ingress(self):
        before = {'services': {'sub2api': {
            'image': 'old', 'container_name': 'sub2api', 'ports': ['8089:8080'],
            'environment': {'DATABASE_HOST': 'db', 'JWT_SECRET': 'test-only'},
            'volumes': [{'type': 'bind', 'source': '/data/current', 'target': '/app/data'},
                        {'type': 'volume', 'source': 'assets', 'target': '/assets'}],
            'networks': {'business': {'aliases': ['sub2api']}}, 'mem_limit': '4g',
            'depends_on': {'database': {'condition': 'service_started'}},
        }}, 'networks': {'business': {'name': 'actual-business'}}, 'volumes': {'assets': {'name': 'actual-assets'}}}
        snapshot = copy.deepcopy(before)
        after = render_candidate(before, 'sub2api', 'sub2api-release-123-1', REFERENCE)
        app = after['services']['sub2api-release-123-1']
        self.assertEqual(before, snapshot)
        self.assertEqual(app['environment'], before['services']['sub2api']['environment'])
        self.assertEqual(app['volumes'], before['services']['sub2api']['volumes'])
        self.assertEqual(app['mem_limit'], '4g')
        self.assertNotIn('ports', app)
        self.assertNotIn('aliases', app['networks']['business'])
        self.assertNotIn('depends_on', app)
        self.assertEqual(after['volumes']['assets'], {'external': True, 'name': 'actual-assets'})
        self.assertEqual(app['labels'][MANAGED_LABEL], 'sub2api')

    def test_web_role_keeps_shared_data_but_has_no_duplicate_maintenance_identity(self):
        for service in ('new-api', 'sub2api'):
            with self.subTest(service=service), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                (root / '.gapless.json').write_text(json.dumps({'enabled': True, 'service': service,
                    'proxy_container': service + '-router', 'drain_seconds': 3600, 'trusted_proxy_ips': ['172.18.0.5'], 'pool_limits': {'max_open': 24, 'max_idle': 8, 'redis_pool': 128, 'redis_min_idle': 16}}))
                recovery = root / 'recovery'
                recovery.mkdir()
                release = GaplessRelease(root, service,
                    'ghcr.io/zhuguoliang1014/' + service + '@sha256:' + 'b' * 64,
                    REVISION, '123-1', recovery)
                env = {'JWT_SECRET': 'test-shared', 'SQL_DSN': 'test-database',
                       'REDIS_CONN_STRING': 'test-redis', 'NODE_TYPE': 'master',
                       'NODE_NAME': 'maintenance', 'BATCH_UPDATE_ENABLED': 'true', 'TRUSTED_PROXIES': '127.0.0.1,172.18.0.1'}
                release.old_info = {'Config': {'Env': [k + '=' + v for k, v in env.items()]}}
                source = {'services': {service: {'image': 'old', 'environment': env,
                          'networks': {'business': {}}, 'volumes': []}},
                          'networks': {'business': {'name': 'actual-business'}}}
                def cmd(*args, **kwargs):
                    if '--format' in args:
                        return json.dumps(source)
                    return ''
                with patch('kamal_deploy.command', side_effect=cmd):
                    release.create()
                result = json.loads((recovery / 'gapless-candidate.json').read_text())
                web = result['services'][release.container]['environment']
                for key in ('SQL_DSN', 'REDIS_CONN_STRING', 'JWT_SECRET', 'BATCH_UPDATE_ENABLED'):
                    self.assertEqual(web[key], env[key])
                if service == 'new-api':
                    self.assertEqual(web['SQL_MAX_OPEN_CONNS'], '24')
                    self.assertEqual(web['NODE_TYPE'], 'slave')
                    self.assertEqual(web['NODE_NAME'], release.container)
                    self.assertEqual(web['TRUSTED_PROXIES'], '127.0.0.1,172.18.0.1,172.18.0.5')
                else:
                    self.assertEqual(web['DATABASE_MAX_OPEN_CONNS'], '24')
                    self.assertEqual(web['REDIS_POOL_SIZE'], '128')
                    self.assertEqual(web['BACKGROUND_JOBS_ENABLED'], 'false')

    def test_replica_uses_own_addresses_and_rejects_unresolved_volumes(self):
        base = {'services': {'sub2api': {'networks': {'a': {
                    'ipv4_address': '10.0.0.2', 'ipv6_address': 'fd00::2',
                    'mac_address': '02:42:ac:11:00:02', 'aliases': ['sub2api'],
                    'priority': 100}}}}, 'networks': {'a': {'name': 'a'}}}
        original = copy.deepcopy(base)
        replica = render_candidate(base, 'sub2api', 'next', REFERENCE)
        self.assertEqual(replica['services']['next']['networks']['a'], {'priority': 100})
        self.assertEqual(replica['networks']['a'], {'name': 'a', 'external': True})
        self.assertEqual(base, original)
        base['services']['sub2api']['networks']['a'] = {}
        base['services']['sub2api']['volumes'] = [{'type': 'volume', 'target': '/app/data'}]
        with self.assertRaises(GaplessError): render_candidate(base, 'sub2api', 'next', REFERENCE)

    def test_success_does_not_retire_old_app_before_durable_receipt(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            release.deploy(lambda: release.events.append('backup'))
            self.assertEqual(release.events, ['backup', 'create-new', 'candidate-health', 'switch:' + release.target, 'ingress-health'])
            self.assertTrue(release.journal.exists())
            self.assertEqual(json.loads(release.journal.read_text())['phase'], 'verified')
            # The caller persists its durable run order/receipt, then finalizes.
            release.complete()
            self.assertEqual(release.events[-1], 'retire:old:8080')
            self.assertFalse(release.journal.exists())

    def test_backup_failure_leaves_old_traffic_and_no_candidate(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            def fail(): raise GaplessError('backup failed')
            with self.assertRaises(GaplessError): release.deploy(fail)
            self.assertEqual(release.route, 'old:8080')
            self.assertEqual(release.events, [])

    def test_failed_ingress_switches_back_before_retiring_candidate(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            release.failed_verify = True
            with self.assertRaises(GaplessError): release.deploy(lambda: None)
            self.assertEqual(release.route, 'old:8080')
            self.assertEqual(release.events[-2:], ['switch:old:8080', 'retire:' + release.target])
            self.assertFalse(release.journal.exists())

    def test_unknown_drain_result_preserves_both_and_blocks_next_release(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            release.uncertain_switch = True
            with self.assertRaises(GaplessError): release.deploy(lambda: None)
            self.assertTrue(release.journal.exists())
            self.assertFalse(any(event.startswith('retire:') for event in release.events))
            again = FakeRelease(directory)
            with self.assertRaises(GaplessError): again.deploy(lambda: None)
            self.assertEqual(again.events, [])

    def test_operator_config_edit_is_not_overwritten_by_rollback(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            release.concurrent_edit = True
            with self.assertRaises(GaplessError): release.deploy(lambda: None)
            self.assertEqual((release.project / '.env').read_text(), 'operator edit')
            self.assertTrue(release.journal.exists())
            self.assertFalse(any(event.startswith('retire:') for event in release.events))

    def test_maintenance_failure_restores_actual_runtime_snapshot_only(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            release.route = release.target
            release.recovery.mkdir()
            resolved = {'services': {'sub2api': {'image': REFERENCE}, 'postgres': {'image': 'production-db'}}}
            calls = []
            def cmd(*args, **kwargs):
                calls.append(args)
                return json.dumps(resolved) if '--format' in args else ''
            def lookup(kind, ref):
                return {'Image': 'actual-old-runtime', 'Config': {'Env': []}} if kind == 'container' else {'Id': 'new-id' if ref == REFERENCE else 'snapshot-id'}
            with patch('kamal_deploy.command', side_effect=cmd), patch('kamal_deploy.inspect', side_effect=lookup), patch.object(release, 'wait_maintenance', side_effect=[GaplessError('bad maintenance'), None]):
                with self.assertRaises(GaplessError):
                    release.update_maintenance()
            saved = json.loads((release.recovery / 'maintenance-rollback.json').read_text())
            self.assertEqual(saved['services']['sub2api']['image'], 'sub2api-maintenance-rollback:123-1')
            self.assertEqual(saved['services']['postgres']['image'], 'production-db')
            starts = [call for call in calls if 'up' in call]
            self.assertEqual(len(starts), 2)
            self.assertTrue(all('--no-deps' in call and call[-1] == 'sub2api' for call in starts))
            self.assertEqual(release.route, release.target, 'maintenance rollback must not cut the new HTTP stream')

    def test_maintenance_rollback_refuses_an_operator_config_edit(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            release.route = release.target
            release.recovery.mkdir()
            calls = []
            def cmd(*args, **kwargs):
                calls.append(args)
                return json.dumps({'services': {'sub2api': {'image': REFERENCE}}}) if '--format' in args else ''
            def bad(*args):
                (release.project / 'docker-compose.yml').write_text('operator edit')
                raise GaplessError('bad maintenance')
            with patch('kamal_deploy.command', side_effect=cmd), patch('kamal_deploy.inspect', return_value={'Image': 'old', 'Id': 'new', 'Config': {'Env': []}}), patch.object(release, 'wait_maintenance', side_effect=bad):
                with self.assertRaisesRegex(GaplessError, 'changed'):
                    release.update_maintenance()
            self.assertEqual((release.project / 'docker-compose.yml').read_text(), 'operator edit')
            self.assertEqual(len([call for call in calls if 'up' in call]), 1)

    def test_streaming_options_are_explicit_and_targets_cannot_inject_flags(self):
        args = deploy_arguments('sub2api', 'next:8080', '/health', 3600)
        self.assertIn('--buffer-responses=false', args)
        self.assertIn('--buffer-requests=false', args)
        self.assertEqual(args[args.index('--drain-timeout') + 1], '3600s')
        for target in ('http://external/path', '--force', 'next:8080;id'):
            with self.assertRaises(GaplessError): deploy_arguments('sub2api', target, '/health', 3600)

    def test_pool_budget_rejects_the_old_oversized_limits(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            self.assertEqual(release.pool_environment()['DATABASE_MAX_OPEN_CONNS'], '24')
            for limits in ({'max_open': 256, 'max_idle': 128},
                           {'max_open': 24, 'max_idle': 25},
                           {'max_open': 24, 'max_idle': 8, 'redis_pool': 4096, 'redis_min_idle': 1}):
                release.config['pool_limits'] = limits
                with self.assertRaises(GaplessError): release.pool_environment()

    def test_schema_identifier_changes_on_schema_but_not_frontend_or_tests(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'model').mkdir()
            (root / 'model/user.go').write_text('schema-v1')
            first = fingerprint(root, 'new-api')
            (root / 'model/user_test.go').write_text('test')
            (root / 'frontend.vue').write_text('ui')
            self.assertEqual(first, fingerprint(root, 'new-api'))
            (root / 'model/user.go').write_text('schema-v2')
            self.assertNotEqual(first, fingerprint(root, 'new-api'))

    def test_schema_change_is_blocked_before_backup_or_start(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            release.config.update({'maintenance_container': 'sub2api', 'legacy_ingress_drained': True,
                                   'multi_instance_reviewed': True, 'baseline_image_id': 'old-image', 'schema_baseline': 'old-schema'})
            old = {'Image': 'old-image', 'State': {'Running': True}, 'Config': {'Env': []}}
            def lookup(kind, name):
                if kind == 'container':
                    return {'Image': 'proxy-image'} if name == 'sub2api-router' else old
                if name == PROXY_IMAGE: return {'Id': 'proxy-image'}
                if name == 'old-image': return {'Config': {'Labels': {SCHEMA_LABEL: 'old-schema'}}}
                return {'Config': {'Labels': {SCHEMA_LABEL: 'new-schema', 'org.opencontainers.image.revision': REVISION}}}
            with patch('kamal_deploy.inspect', side_effect=lookup):
                with self.assertRaisesRegex(GaplessError, 'schema'):
                    GaplessRelease.verify_initial(release)
            self.assertEqual(release.events, [])

    def test_retirement_never_forces_a_slow_cleanup_or_touches_maintenance(self):
        with tempfile.TemporaryDirectory() as directory:
            release = FakeRelease(directory)
            release.config['maintenance_container'] = 'sub2api'
            info = {'Config': {'Labels': {MANAGED_LABEL: 'sub2api'}}, 'State': {'Running': True}}
            with patch('kamal_deploy.inspect', return_value=info), patch('kamal_deploy.command') as cmd, patch('kamal_deploy.time.monotonic', side_effect=[0, 121]):
                status = GaplessRelease.retire(release, 'old:8080')
                self.assertIn('retained', status)
                cmd.assert_called_once_with('docker', 'kill', '--signal', 'SIGTERM', 'old')
            with patch('kamal_deploy.inspect', return_value=info), patch('kamal_deploy.command') as cmd:
                self.assertIn('maintenance', GaplessRelease.retire(release, 'sub2api:8080'))
                cmd.assert_not_called()


if __name__ == '__main__':
    unittest.main()

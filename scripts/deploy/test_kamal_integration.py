"""Real kamal-proxy tests on an isolated Docker bridge; no production traffic.

Run on a Docker host with KAMAL_INTEGRATION=1. The fixture only listens on the
new bridge address and proxy ports are published exclusively on loopback.
"""
import concurrent.futures
import http.server
import json
import os
from pathlib import Path
import subprocess
import threading
import time
import unittest
import urllib.request

from kamal_deploy import PROXY_IMAGE, deploy_arguments


@unittest.skipUnless(os.environ.get('KAMAL_INTEGRATION') == '1', 'requires isolated Docker fixture')
class KamalIntegrationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.prefix = 'gapless-qa-' + str(os.getpid())
        cls.created = []
        cls.network = cls.prefix + '-net'
        cls.cmd('docker', 'network', 'create', cls.network)
        cls.created.append(('network', cls.network))
        cls.addClassCleanup(cls.cleanup)
        network = json.loads(cls.cmd('docker', 'network', 'inspect', cls.network))[0]
        cls.fixture = cls.prefix + '-fixture'
        folder = str(Path(__file__).resolve().parent)
        cls.cmd('docker', 'run', '-d', '--name', cls.fixture, '--network', cls.network,
                '-p', '127.0.0.1::13000', '-v', folder + ':/qa:ro',
                'python:3.13-alpine', 'python', '/qa/test_kamal_integration.py',
                '--fixture', '--sub2-origin', 'http://' + cls.prefix + '-sub2api:8080')
        cls.created.append(('container', cls.fixture))
        info = json.loads(cls.cmd('docker', 'inspect', cls.fixture))[0]
        published = info['NetworkSettings']['Ports']['13000/tcp'][0]['HostPort']
        cls.control = 'http://127.0.0.1:' + published
        deadline = time.monotonic() + 10
        while True:
            try:
                cls.metadata()
                break
            except Exception:
                if time.monotonic() > deadline:
                    raise
                time.sleep(.1)
        cls.apps = {version: cls.fixture + ':' + str(13001 + index)
                    for index, version in enumerate(('sub-old', 'sub-new', 'api-old', 'api-new', 'unhealthy'))}
        for app in ('sub2api', 'new-api'):
            name = cls.prefix + '-' + app
            cls.cmd('docker', 'run', '-d', '--name', name, '--network', cls.network,
                    '-p', '127.0.0.1::8080', PROXY_IMAGE,
                    'kamal-proxy', 'run', '--http-port', '8080', '--https-port', '8443')
            cls.created.append(('container', name))
            deadline = time.monotonic() + 10
            while True:
                try:
                    cls.cmd('docker', 'exec', name, 'kamal-proxy', 'list', '--json')
                    break
                except subprocess.CalledProcessError:
                    if time.monotonic() > deadline:
                        raise
                    time.sleep(.1)
            info = json.loads(cls.cmd('docker', 'inspect', name))[0]
            port = info['NetworkSettings']['Ports']['8080/tcp'][0]['HostPort']
            setattr(cls, app.replace('-', '_') + '_origin', f'http://127.0.0.1:{port}')
        cls.deploy('sub2api', cls.apps['sub-old'])
        cls.deploy('new-api', cls.apps['api-old'])

    @classmethod
    def cmd(cls, *args, timeout=30):
        result = subprocess.run(args, capture_output=True, text=True, timeout=timeout)
        if result.returncode:
            raise subprocess.CalledProcessError(result.returncode, args, output=result.stdout, stderr=result.stderr)
        return result.stdout

    @classmethod
    def cleanup(cls):
        for kind, name in reversed(cls.created):
            subprocess.run(['docker', kind, 'rm', '-f', name] if kind == 'container'
                           else ['docker', 'network', 'rm', name], capture_output=True)

    @classmethod
    def handler(cls, version):
        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_GET(self):
                if self.path == '/fixture/state':
                    with cls.lock:
                        body = json.dumps({'seen': cls.seen, 'disconnected': list(cls.disconnected)}).encode()
                    self.send_response(200)
                    self.send_header('Content-Length', str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                    return
                if self.path.startswith('/fixture/release/'):
                    key = self.path.rsplit('/', 1)[1]
                    with cls.lock:
                        cls.releases.setdefault(key, threading.Event()).set()
                    self.send_response(200)
                    self.send_header('Content-Length', '0')
                    self.end_headers()
                    return
                if self.path.startswith('/health') or self.path.startswith('/api/status'):
                    status = 503 if version == 'unhealthy' else 200
                    body = json.dumps({'status': 'ok', 'success': True}).encode()
                    self.send_response(status)
                    self.send_header('Content-Length', str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                    return
                if self.path == '/version':
                    body = version.encode()
                    self.send_response(200)
                    self.send_header('Content-Length', str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                    return
                if self.path.startswith('/stream/'):
                    key = self.path.rsplit('/', 1)[1]
                    self.send_response(200)
                    self.send_header('Content-Type', 'text/event-stream')
                    self.send_header('Cache-Control', 'no-cache')
                    self.send_header('X-Fixture-App', version)
                    self.end_headers()
                    if version.startswith('api-'):
                        # Simulate new-api -> sub2api with real HTTP streaming.
                        try:
                            with urllib.request.urlopen(cls.sub2api_origin + self.path, timeout=20) as upstream:
                                while True:
                                    chunk = upstream.readline()
                                    if not chunk:
                                        break
                                    self.wfile.write(chunk)
                                    self.wfile.flush()
                        except (BrokenPipeError, ConnectionResetError):
                            cls.disconnected.add(key)
                        return
                    with cls.lock:
                        cls.seen[key] = version
                        release = cls.releases.setdefault(key, threading.Event())
                    try:
                        self.wfile.write(('data: ' + json.dumps({'version': version, 'index': 0}) + '\n\n').encode())
                        self.wfile.flush()
                        if not release.wait(20):
                            return
                        self.wfile.write(('data: ' + json.dumps({'version': version, 'index': 1}) + '\n\ndata: [DONE]\n\n').encode())
                        self.wfile.flush()
                    except (BrokenPipeError, ConnectionResetError):
                        cls.disconnected.add(key)
                    return
                self.send_error(404)
        return Handler

    @classmethod
    def deploy(cls, app, target, **overrides):
        health = '/health' if app == 'sub2api' else '/api/status'
        args = deploy_arguments(app, target, health, 60)
        for flag, value in overrides.items():
            name = '--' + flag.replace('_', '-')
            if name in args:
                args[args.index(name) + 1] = value
            else:
                args.extend([name, value])
        return cls.cmd('docker', 'exec', cls.prefix + '-' + app, *args, timeout=25)

    @classmethod
    def route(cls, app):
        state = json.loads(cls.cmd('docker', 'exec', cls.prefix + '-' + app, 'kamal-proxy', 'list', '--json'))
        return state[app]['targets'][0]

    @classmethod
    def metadata(cls):
        with urllib.request.urlopen(cls.control + '/fixture/state', timeout=5) as response:
            return json.load(response)

    def release(self, key):
        with urllib.request.urlopen(self.control + '/fixture/release/' + key, timeout=5) as response:
            response.read()

    def begin(self, key):
        response = urllib.request.urlopen(self.new_api_origin + '/stream/' + key, timeout=15)
        first = response.readline()
        self.assertIn(b'"index": 0', first, 'first SSE frame must reach client before the upstream can finish')
        self.assertEqual(response.readline(), b'\n')
        return response

    def test_01_sub2_switch_preserves_inflight_sse_and_routes_new_requests(self):
        response = self.begin('sub2-switch')
        self.assertEqual(self.metadata()['seen']['sub2-switch'], 'sub-old')
        with concurrent.futures.ThreadPoolExecutor() as pool:
            future = pool.submit(self.deploy, 'sub2api', self.apps['sub-new'])
            deadline = time.monotonic() + 10
            while self.route('sub2api') != self.apps['sub-new']:
                if time.monotonic() > deadline:
                    self.fail('new target not selected')
                time.sleep(.05)
            self.assertFalse(future.done(), 'deploy must wait for the old SSE to finish')
            with urllib.request.urlopen(self.sub2api_origin + '/version') as new:
                self.assertEqual(new.read(), b'sub-new')
            self.release('sub2-switch')
            tail = response.read()
            response.close()
            self.assertIn(b'sub-old', tail)
            self.assertIn(b'[DONE]', tail)
            future.result(timeout=10)
        self.assertNotIn('sub2-switch', self.metadata()['disconnected'])

    def test_02_newapi_switch_preserves_two_hop_stream(self):
        response = self.begin('api-switch')
        self.assertEqual(response.headers.get('X-Fixture-App'), 'api-old')
        with concurrent.futures.ThreadPoolExecutor() as pool:
            future = pool.submit(self.deploy, 'new-api', self.apps['api-new'])
            deadline = time.monotonic() + 10
            while self.route('new-api') != self.apps['api-new']:
                if time.monotonic() > deadline:
                    self.fail('new API target not selected')
                time.sleep(.05)
            self.assertFalse(future.done())
            with urllib.request.urlopen(self.new_api_origin + '/version') as new:
                self.assertEqual(new.read(), b'api-new')
            self.release('api-switch')
            tail = response.read()
            response.close()
            self.assertIn(b'sub-new', tail)
            self.assertIn(b'[DONE]', tail)
            future.result(timeout=10)
        self.assertNotIn('api-switch', self.metadata()['disconnected'])

    def test_03_unhealthy_candidate_keeps_old_route_and_stream(self):
        response = self.begin('failed-health')
        before = self.route('sub2api')
        with self.assertRaises(subprocess.CalledProcessError):
            self.deploy('sub2api', self.apps['unhealthy'], deploy_timeout='300ms', health_check_timeout='100ms')
        self.assertEqual(self.route('sub2api'), before)
        self.release('failed-health')
        self.assertIn(b'[DONE]', response.read())
        response.close()
        self.assertNotIn('failed-health', self.metadata()['disconnected'])

    def test_04_proxy_restart_restores_saved_target(self):
        before = self.route('sub2api')
        self.cmd('docker', 'restart', self.prefix + '-sub2api')
        deadline = time.monotonic() + 10
        while True:
            try:
                after = self.route('sub2api')
                break
            except subprocess.CalledProcessError:
                if time.monotonic() > deadline:
                    raise
                time.sleep(.1)
        self.assertEqual(after, before)
        info = json.loads(self.cmd('docker', 'inspect', self.prefix + '-sub2api'))[0]
        port = info['NetworkSettings']['Ports']['8080/tcp'][0]['HostPort']
        type(self).sub2api_origin = f'http://127.0.0.1:{port}'
        with urllib.request.urlopen(self.sub2api_origin + '/version') as response:
            self.assertEqual(response.read(), b'sub-new')

    def test_05_finite_drain_timeout_does_cancel_remaining_stream(self):
        # Explicitly document the upstream framework's finite drain boundary;
        # a zero deploy exit code is not proof that no request hit this limit.
        response = self.begin('timeout-boundary')
        self.deploy('sub2api', self.apps['sub-old'], drain_timeout='200ms')
        tail = response.read()
        response.close()
        self.assertNotIn(b'[DONE]', tail)
        self.release('timeout-boundary')


if __name__ == '__main__':
    import sys
    if '--fixture' in sys.argv:
        cls = KamalIntegrationTests
        cls.sub2api_origin = sys.argv[sys.argv.index('--sub2-origin') + 1]
        cls.releases, cls.seen, cls.disconnected = {}, {}, set()
        cls.lock = threading.Lock()
        for index, version in enumerate(('sub-old', 'sub-new', 'api-old', 'api-new', 'unhealthy')):
            server = http.server.ThreadingHTTPServer(('0.0.0.0', 13001 + index), cls.handler(version))
            server.daemon_threads = True
            threading.Thread(target=server.serve_forever, daemon=True).start()
        control = http.server.ThreadingHTTPServer(('0.0.0.0', 13000), cls.handler('control'))
        control.serve_forever()
    else:
        unittest.main(verbosity=2)

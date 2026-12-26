import base64
import json
import subprocess
import unittest
from unittest.mock import patch

import push


def envelope(*nodes):
    raw = json.dumps({'nodes': nodes}).encode()
    return {'payload': base64.b64encode(raw).decode()}


class TestTarget(unittest.TestCase):
    node = dict(id='xdata', enabled=True, type='s3', target='xdata',
                endpoints={'dual': 'https://r2.pid.im'})

    def test_binding(self):
        self.assertFalse(push.enabled(envelope()))
        self.assertFalse(push.enabled(envelope(dict(self.node, enabled=False))))
        self.assertTrue(push.enabled(envelope(self.node)))
        for change in [dict(target='other'), dict(type='http'), dict(endpoints={'dual': 'https://example.com'})]:
            with self.assertRaises(ValueError):
                push.enabled(envelope(self.node | change))
        with self.assertRaises(ValueError):
            push.enabled(envelope(self.node, self.node))

    @patch('push.os.execve')
    @patch('push.Path.read_bytes')
    @patch('push.subprocess.run')
    def test_signed_upload(self, verify, read, execute):
        env = dict(DIST_PUBLIC_KEYS='test', DIST_HOSTS='example.com', R2_ACCOUNT_ID='0' * 32,
                   R2_ACCESS_KEY_ID='test-access', R2_SECRET_ACCESS_KEY='test-secret')
        verify.side_effect = subprocess.CalledProcessError(1, 'verify-dist')
        with self.assertRaises(subprocess.CalledProcessError):
            push.sync([], env)
        read.assert_not_called()
        verify.side_effect = None
        read.return_value = json.dumps(envelope()).encode()
        push.sync([], env)
        execute.assert_not_called()
        read.return_value = json.dumps(envelope(self.node)).encode()
        for options in ([], ['--if-changed']):
            push.sync(options, env)
            self.assertEqual(verify.call_args.kwargs['env'], {'DIST_PUBLIC_KEYS': 'test'})
            _, args, child = execute.call_args.args
            self.assertEqual(args, [push.BIN, 'push', '--node', 'xdata', '--out', push.ROOT] + options)
            self.assertEqual(set(child), {'DIST_PUBLIC_KEYS', 'DIST_HOSTS', 'DIST_TARGETS'})
            self.assertEqual(json.loads(child['DIST_TARGETS']), push.target(env))

    def test_scope(self):
        env = dict(R2_ACCOUNT_ID='0' * 32, R2_ACCESS_KEY_ID='fake', R2_SECRET_ACCESS_KEY='fake')
        cfg = push.target(env)['xdata']
        self.assertEqual(cfg['endpoint'], 'https://' + '0' * 32 + '.r2.cloudflarestorage.com')
        self.assertEqual((cfg['bucket'], cfg['prefix']), ('planet-data', ''))
        for v in ('', 'evil.example', 'a' * 31 + '/'):
            with self.assertRaises(ValueError):
                push.target(env | {'R2_ACCOUNT_ID': v})
        with self.assertRaises(ValueError):
            push.target(env | {'R2_SECRET_ACCESS_KEY': ''})

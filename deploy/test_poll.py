import base64
import hashlib
import json
import subprocess
import unittest
from unittest.mock import Mock, patch

from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

import notify_r2
import poll


def project(name='data', **source):
    return {'id': name, 'enabled': True,
            'source': {'repo': 'owner/' + name, 'type': 'github-release', **source}}


def release(tag):
    return {'draft': False, 'prerelease': False, 'tag_name': tag}


class PollTests(unittest.TestCase):
    def test_trust(self):
        key = Ed25519PrivateKey.generate()
        pub = key.public_key().public_bytes(serialization.Encoding.Raw, serialization.PublicFormat.Raw)
        data = json.dumps({'projects': [{'id': 'data', 'enabled': True,
                                        'latest': {'version': 'v1'}}]}).encode()
        envelope = {'key_id': hashlib.sha256(pub).hexdigest()[:16],
                    'payload': base64.b64encode(data),
                    'signature': base64.b64encode(key.sign(data))}
        keys = base64.b64encode(pub).decode()
        self.assertEqual(poll.versions(envelope, keys), {'data': 'v1'})
        envelope['payload'] = base64.b64encode(data.replace(b'v1', b'v2'))
        with self.assertRaises(ValueError):
            poll.versions(envelope, keys)

    @patch('poll.subprocess.run')
    def test_same_tag_and_exclusions(self, run):
        fetch = Mock(return_value=release('v1'))
        projects = [project(), project('pinned', tag='p1'),
                    dict(project('off'), enabled=False), dict(project('old'), archived=True)]
        result = poll.check(projects, {'data': 'v1', 'pinned': 'p1'}, fetch=fetch)
        fetch.assert_called_once_with('repos/owner/data/releases/latest')
        self.assertEqual(result, ([], []))
        self.assertEqual(poll.dispatch('owner/dist', *result), 0)
        run.assert_not_called()

    @patch('poll.subprocess.run')
    def test_changes_and_failures_are_independent(self, run):
        fetch = Mock(side_effect=[release('v2'), subprocess.TimeoutExpired('gh', 2),
                                  dict(release('v2'), prerelease=True), dict(release('v2'), draft=True)])
        result = poll.check([project(n) for n in ('data', 'toolbox', 'beta', 'draft')],
                            {'data': 'v1'}, fetch=fetch)
        self.assertEqual(result, (['data'], ['toolbox', 'beta', 'draft']))
        self.assertEqual(poll.dispatch('owner/dist', *result), 1)
        run.assert_called_once_with(['gh', 'workflow', 'run', 'publish.yml', '--repo',
                                     'owner/dist', '--ref', 'main', '-f', 'action=check',
                                     '-f', 'project=data'], timeout=30, check=True)

    @patch('poll.subprocess.run')
    def test_batch_and_other_sources(self, run):
        projects = [project(), project('toolbox'), project('external', type='manifest')]
        result = poll.check(projects, {}, fetch=lambda _: release('v1'))
        self.assertEqual(result, (['data', 'toolbox'], []))
        self.assertEqual(poll.dispatch('owner/dist', *result), 0)
        self.assertEqual(run.call_count, 1)
        self.assertEqual(run.call_args.args[0][-1], 'action=check')
        self.assertEqual(poll.check(projects, {}, slow=True, fetch=self.fail), (['external'], []))

    @patch('notify_r2.subprocess.run')
    def test_r2_dispatch(self, run):
        nodes = [{'id': 'xdata', 'type': 's3', 'enabled': True, 'projects': ['data', 'toolbox', 'new-app']}]
        env = {'DIST_DELEGATED_NODES': 'xdata', 'GH_TOKEN': 'test-only'}
        notify_r2.notify(nodes, 'data', {})
        notify_r2.notify(nodes, 'data', dict(env, GH_TOKEN=''))
        notify_r2.notify(nodes, 'other', env)
        notify_r2.notify([dict(nodes[0], enabled=False)], '', env)
        run.assert_not_called()
        notify_r2.notify(nodes, 'new-app', env)
        run.assert_called_once_with(['gh', 'workflow', 'run', 'distributor-r2.yml',
                                     '--repo', 'jesongit/planet-data', '--ref', 'main'],
                                    env=env, timeout=30, check=True)
        run.side_effect = subprocess.CalledProcessError(1, 'gh')
        with patch('builtins.print') as log:
            notify_r2.notify(nodes, '', env)
            self.assertIn('::warning::', log.call_args.args[0])

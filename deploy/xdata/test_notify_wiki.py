import base64
import json
import subprocess
import unittest
from unittest.mock import Mock, patch

import notify_wiki as wiki
import test_push


REF = dict(project='data', version='data-9', revision=3, sha256='a' * 64,
           path='projects/data/data-9/r3.json')
READY = dict(id='xdata', projects={'data': dict(REF, synced_at='2026-12-26T05:00:00Z')})
EVENT = dict(event_type='planet-data-ready',
             client_payload=dict(version='data-9', revision=3, sha256='a' * 64))


def index(ref):
    return json.dumps(dict(projects=[dict(id='data', enabled=True, latest=ref)]))


class TestNotification(unittest.TestCase):
    def setUp(self):
        self.verify = self.enterContext(patch('push.verify', return_value=index(REF)))
        self.read = self.enterContext(patch('push.Path.read_bytes'))
        self.read.return_value = json.dumps(test_push.envelope(dict(test_push.TestTarget.node, projects=['data'])))
        self.send = Mock()

    def test_missing_token(self):
        wiki.notify('', self.send)
        self.verify.assert_not_called()
        self.send.assert_not_called()

    @patch('push.Path.is_file', return_value=True)
    def test_v2_requires_v2_ready(self, _):
        ref = REF | dict(path='projects/data/releases/3.json')
        doc = dict(projects=[dict(id='data', enabled=True, latest=ref)],
                   nodes=[dict(test_push.TestTarget.node, projects=['data'])])
        self.read.return_value = json.dumps(dict(payload=base64.b64encode(json.dumps(doc).encode()).decode()))
        ready = dict(ref, protocol=2, node='xdata')
        send = Mock(side_effect=[ready, dict(releaseSequence=8), None])
        wiki.notify('test', send)
        self.assertEqual(send.call_args_list[0].args, ('r2.pid.im', '/v2/ready/data.json'))
        payload = EVENT['client_payload'] | dict(protocol=2, project='data')
        self.assertEqual(send.call_args.args[-1]['client_payload'], payload)
        with self.assertRaises(wiki.NotificationError):
            wiki.notify('test', Mock(return_value=ready | dict(protocol=1)))

    def test_unverified_snapshot(self):
        self.verify.side_effect = subprocess.CalledProcessError(1, 'verify-dist')
        with self.assertRaises(subprocess.CalledProcessError):
            wiki.notify('test', self.send)
        self.read.assert_not_called()
        self.send.assert_not_called()

    def test_unbound_or_unpublished(self):
        self.verify.return_value = index(None)
        wiki.notify('test', self.send)
        self.verify.return_value = index(REF)
        self.read.return_value = json.dumps(test_push.envelope(dict(test_push.TestTarget.node, projects=['toolbox'])))
        wiki.notify('test', self.send)
        self.send.assert_not_called()

    def test_reject_bad_ref(self):
        for change in [dict(version='data-09'), dict(version='other'), dict(project='other'),
                       dict(revision=True), dict(revision=0), dict(sha256='A' * 64), dict(path='x')]:
            self.verify.return_value = index(REF | change)
            with self.assertRaises(ValueError):
                wiki.notify('test', self.send)
        self.send.assert_not_called()

    def test_public_node_must_match_entire_reference(self):
        mismatches = [dict(id='other', projects=READY['projects'])]
        for change in [dict(version='data-8'), dict(revision=2), dict(revision=3.0),
                       dict(sha256='b' * 64), dict(path='other'), dict(project='toolbox')]:
            mismatches.append(dict(id='xdata', projects={'data': REF | change}))
        for state in mismatches:
            send = Mock(return_value=state)
            with self.assertRaises(wiki.NotificationError):
                wiki.notify('test', send)
            send.assert_called_once_with('r2.pid.im', '/status.json')

    def test_no_duplicate_or_rollback(self):
        for current in [9, 10]:
            send = Mock(side_effect=[READY, dict(releaseSequence=current)])
            wiki.notify('test', send)
            self.assertEqual(send.call_count, 2)

    def test_manual_verification_dispatches_only_same_version(self):
        send = Mock(side_effect=[READY, dict(releaseSequence=9), None])
        wiki.notify('test', send, verify_notification=True)
        send.assert_called_with('api.github.com', '/repos/jesongit/planet_wiki/dispatches', 'test', EVENT)
        self.assertEqual(send.call_count, 3)
        for current in [8, 10]:
            send = Mock(side_effect=[READY, dict(releaseSequence=current)])
            with self.assertRaises(wiki.NotificationError):
                wiki.notify('test', send, verify_notification=True)
            self.assertEqual(send.call_count, 2)

    def test_verification_requires_token_and_active_target(self):
        with self.assertRaises(wiki.NotificationError):
            wiki.notify('', self.send, verify_notification=True)
        self.verify.return_value = index(None)
        with self.assertRaises(wiki.NotificationError):
            wiki.notify('test', self.send, verify_notification=True)
        self.send.assert_not_called()

    @patch.dict('os.environ', {'VERIFY_NOTIFICATION': 'true'}, clear=True)
    def test_manual_verification_exits_with_error_without_authorization(self):
        self.assertEqual(wiki.main(), 1)
        self.verify.assert_not_called()

    def test_invalid_site_state(self):
        for current in ['8', True, 0, -1, None]:
            send = Mock(side_effect=[READY, dict(releaseSequence=current)])
            with self.assertRaises(wiki.NotificationError):
                wiki.notify('test', send)
            self.assertEqual(send.call_count, 2)

    def test_repeat_until_site_catches_up(self):
        # 即使上一轮已经返回 204，网站落后时仍应补发。
        self.send.side_effect = [READY, dict(releaseSequence=8), TimeoutError(),
                                 READY, dict(releaseSequence=8), None,
                                 READY, dict(releaseSequence=8), None,
                                 READY, dict(releaseSequence=9)]
        with self.assertRaises(TimeoutError):
            wiki.notify('test', self.send)
        for _ in range(3):
            wiki.notify('test', self.send)
        attempts = self.send.call_args_list
        self.assertEqual(len(attempts), 11)
        for start in [0, 3, 6]:
            self.assertEqual(attempts[start].args, ('r2.pid.im', '/status.json'))
            self.assertEqual(attempts[start+1].args, ('xbgd.pid.im', '/data/manifest.json'))
            self.assertEqual(attempts[start+2].args,
                             ('api.github.com', '/repos/jesongit/planet_wiki/dispatches', 'test', EVENT))

    @patch('notify_wiki.HTTPSConnection')
    def test_only_dispatch_receives_auth_and_requires_204(self, connection):
        conn = connection.return_value
        response = conn.getresponse.return_value
        response.read.return_value = b'{}'
        response.status = 200
        wiki.request('example.com', '/')
        self.assertNotIn('Authorization', conn.request.call_args.kwargs['headers'])
        for status in [200, 302, 403, 500]:
            response.status = status
            with self.assertRaises(wiki.NotificationError):
                wiki.request('example.com', '/', 'test', EVENT)
        response.status = 204
        wiki.request('example.com', '/', 'test', EVENT)
        method, _, raw, headers = conn.request.call_args.args
        self.assertEqual(method, 'POST')
        self.assertEqual(json.loads(raw), EVENT)
        self.assertEqual(headers['Authorization'], 'Bearer test')
        self.assertEqual(conn.request.call_count, 6)
        self.assertEqual(conn.close.call_count, 6)

    @patch('notify_wiki.notify', side_effect=OSError('sensitive'))
    @patch('builtins.print')
    def test_request_failure_does_not_log_sensitive_content(self, log, _):
        self.assertEqual(wiki.main(), 1)
        self.assertNotIn('sensitive', str(log.call_args))

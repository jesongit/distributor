import unittest

import push


class TestTarget(unittest.TestCase):
    def test_scope(self):
        env = dict(R2_ACCOUNT_ID='0' * 32, R2_ACCESS_KEY_ID='fake', R2_SECRET_ACCESS_KEY='fake')
        cfg = push.target(env)['xdata']
        self.assertEqual(cfg['endpoint'], 'https://' + '0' * 32 + '.r2.cloudflarestorage.com')
        self.assertEqual((cfg['bucket'], cfg['prefix']), ('planet-data', 'distributor/'))
        for v in ('', 'evil.example', 'a' * 31 + '/'):
            with self.assertRaises(ValueError):
                push.target(env | {'R2_ACCOUNT_ID': v})
        with self.assertRaises(ValueError):
            push.target(env | {'R2_SECRET_ACCESS_KEY': ''})

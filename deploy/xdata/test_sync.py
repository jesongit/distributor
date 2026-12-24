import base64
import hashlib
import io
import json
import unittest
import zipfile
from unittest.mock import patch

from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

import source
import sync


class Store:
    def __init__(self):
        self.data = {}
        self.puts = []

    def get_paginator(self, name):
        return self

    def paginate(self, Bucket):
        yield {}
        for k, v in self.data.items():
            yield {'Contents': [{'Key': k, 'Size': len(v), 'ETag': hashlib.md5(v).hexdigest()}]}

    def get_object(self, Bucket, Key):
        body = self.data[Key]
        return {'Body': io.BytesIO(body), 'ETag': hashlib.md5(body).hexdigest()}

    def put_object(self, Key, Body, **kwargs):
        if Key in self.data:
            if kwargs.get('IfMatch') != hashlib.md5(self.data[Key]).hexdigest():
                raise ValueError('并发写入')
        elif kwargs.get('IfNoneMatch') != '*':
            raise ValueError('缺少条件限制')
        self.puts.append(Key)
        self.data[Key] = Body


class Tests(unittest.TestCase):
    def setUp(self):
        self.key = Ed25519PrivateKey.generate()
        self.store = Store()
        self.enterContext(patch.object(sync, 'signed', lambda raw: source.signed(raw, self.key.public_key())))

    def raw(self, seq, extra=''):
        p = json.dumps(dict(sequence=seq, schemaVersion='1.0.0', extra=extra)).encode()
        return json.dumps(dict(payload=base64.b64encode(p).decode(),
                               signature=base64.b64encode(self.key.sign(p)).decode())).encode()

    def run_sync(self, seq=3, promote=True, fetch=None, extra=''):
        raw = self.raw(seq, extra)
        sync.publish(self.store, raw, {f'releases/data-{seq}/{sync.ENTRY}': raw, 'images/a.webp': b'a'},
                     promote, fetch or (lambda *_: raw))

    def test_update_repeat_backfill(self):
        self.run_sync()
        self.assertEqual(self.store.puts[-1], sync.ENTRY)
        self.run_sync()
        self.assertEqual(len(self.store.puts), 3)
        self.run_sync(4)
        self.assertEqual(len(self.store.puts), 5)
        self.run_sync(3, False)
        with self.assertRaises(ValueError):
            self.run_sync(3)
        with self.assertRaises(ValueError):
            self.run_sync(4, extra='conflict')
        self.assertEqual(self.store.data[sync.ENTRY], self.raw(4))

    def test_latest_changed_and_retry(self):
        with self.assertRaises(ValueError):
            self.run_sync(fetch=lambda *_: self.raw(4))
        self.assertNotIn(sync.ENTRY, self.store.data)
        self.run_sync()
        self.assertEqual(len(self.store.puts), 3)

    def test_failure_never_promotes(self):
        self.run_sync()
        with patch.object(self.store, 'put_object', side_effect=OSError), self.assertRaises(OSError):
            self.run_sync(4)
        self.assertEqual(self.store.data[sync.ENTRY], self.raw(3))
        self.store.data['images/a.webp'] = b'b'
        with self.assertRaises(ValueError):
            self.run_sync(4)

    def test_reject_bad_inputs(self):
        with self.assertRaises(InvalidSignature):
            source.signed(self.raw(3))
        with self.assertRaises(ValueError):
            source.snapshot('../data-3')
        with self.assertRaises(ValueError):
            source.attachment(dict(tag='data-3', name='data.zip', size=1, sha256='0'*64),
                              'data.zip', lambda *_: b'x')
        buf = io.BytesIO()
        with zipfile.ZipFile(buf, 'w') as z:
            z.writestr('../bad.json', b'{}')
        with self.assertRaises(ValueError):
            source.unpack(buf.getvalue(), r'[a-z]+\.json', 128)

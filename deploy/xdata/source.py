"""只读取公开签名发行版。下载的数据只在内存解析，不解压到工作区。"""
import base64
import hashlib
import io
import json
import re
import time
import urllib.request
import zipfile
from pathlib import Path

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

REPO = 'jesongit/planet-data'
BASE = f'https://github.com/{REPO}/releases'
ENTRY = 'planet-data.json'
TIERS = ('thumb', 'standard', 'hd')
MIB = 1024 * 1024
KEY = Ed25519PublicKey.from_public_bytes(base64.b64decode(
    (Path(__file__).resolve().parent / 'signing.pub').read_bytes().strip(), validate=True))


def check(ok, message):
    if not ok:
        raise ValueError(message)


def tag_number(tag):
    check(re.fullmatch(r'data-[1-9][0-9]{0,15}', tag), '无效发布标签')
    return int(tag[5:])


def digest(data):
    return hashlib.sha256(data).hexdigest()


def signed(raw, key=KEY):
    envelope = json.loads(raw)
    payload = base64.b64decode(envelope['payload'], validate=True)
    key.verify(base64.b64decode(envelope['signature'], validate=True), payload)
    meta = json.loads(payload)
    check(type(meta['sequence']) is int and meta['sequence'] >= 3, '不支持旧发布协议')
    check(re.fullmatch(r'1\.\d+\.\d+', meta['schemaVersion']), '需审查新主版本分发协议')
    return meta, digest(payload)


def download(url, limit):
    for attempt in range(4):
        try:
            with urllib.request.urlopen(url, timeout=60) as response:
                check(response.url.startswith('https://'), '下载需要 HTTPS')
                data = response.read(limit + 1)
                check(len(data) <= limit, '超过下载限制')
                return data
        except OSError:
            if attempt == 3:
                raise
            time.sleep(2 ** attempt)


def attachment(ref, name, fetch):
    tag_number(ref['tag'])
    check(ref['name'] == name and 0 < ref['size'] <= 128 * MIB, '附件描述错误')
    data = fetch(f"{BASE}/download/{ref['tag']}/{name}", ref['size'])
    check(len(data) == ref['size'] and digest(data) == ref['sha256'], f'附件损坏 {name}')
    return data


def unpack(data, pattern, limit):
    files = {}
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        check(sum(x.file_size for x in archive.infolist()) <= 256 * MIB, '解压超限')
        for row in archive.infolist():
            name = row.filename
            check(re.fullmatch(pattern, name) and name not in files and row.file_size <= limit
                  and (row.external_attr >> 16) & 0o170000 in (0, 0o100000), '非法 ZIP 成员')
            files[name] = archive.read(row)
    return files


def snapshot(tag='latest', fetch=download):
    if tag != 'latest':
        tag_number(tag)
    path = 'latest/download' if tag == 'latest' else f'download/{tag}'
    raw = fetch(f'{BASE}/{path}/{ENTRY}', 65536)
    meta, _ = signed(raw)
    actual = f"data-{meta['sequence']}"
    check(tag in ('latest', actual), '签名序号与目标标签不匹配')
    prefix = f'releases/{actual}/'
    index = attachment(meta['packages'], 'index-packages.json', fetch)
    history = attachment(meta['history'], 'history.json', fetch)
    packages = json.loads(index)['files']
    files = unpack(attachment(packages['data.zip'], 'data.zip', fetch),
                   r'(?:[a-z0-9_-]+/)*[a-z0-9_-]+\.json', 32 * MIB)
    manifest = files.pop('manifest.json')
    check(digest(manifest) == meta['branches']['data']['sha256'], '清单不匹配')
    catalog = json.loads(manifest)
    for field in ('schemaVersion', 'game', 'sourceId'):
        check(catalog[field] == meta[field], f'清单与签名不一致 {field}')
    check(files.keys() == catalog['files'].keys(), '数据目录不完整')
    for name, data in files.items():
        ref = catalog['files'][name]
        check(len(data) == ref['size'] and digest(data) == ref['sha256'], f'数据损坏 {name}')
        json.loads(data)
    extras = {'manifest.json': manifest, ENTRY: raw, 'index-packages.json': index, 'history.json': history}
    check(not files.keys() & extras.keys(), '保留路径冲突')
    objects = {prefix + k: v for k, v in (files | extras).items()}
    images = json.loads(files['assets/images.json'])['files']
    check(images and all(re.fullmatch('[0-9a-f]{64}', k) for k in images), '无效图片索引')
    for tier in TIERS:
        for shard in '0123456789abcdef':
            name = f'images-{tier}-{shard}.zip'
            expected = {v[tier] for k, v in images.items() if k.startswith(shard)}
            if not expected:
                continue
            members = unpack(attachment(packages[name], name, fetch),
                             shard + r'/[0-9a-f]{64}\.webp', 16 * MIB)
            check(members.keys() == expected, f'图片引用不完整 {name}')
            for key, data in members.items():
                check(digest(data) == key[2:-5] and data[8:12] == b'WEBP', f'图片损坏 {key}')
                objects[f'images/{tier}/{key}'] = data
    return raw, objects

"""镜像已认证的发行版。历史对象只增不改，最后按条件切换入口。"""
import argparse
import base64
import hashlib
import os
import re
from concurrent.futures import ThreadPoolExecutor

import boto3
from botocore.config import Config

from source import BASE, ENTRY, check, download, signed, snapshot

BUCKET = 'planet-data'
IMMUTABLE = 'public, max-age=31536000, immutable, no-transform'
CURRENT = 'no-store, max-age=0'


def connect():
    account = os.environ['R2_ACCOUNT_ID']
    check(re.fullmatch('[a-f0-9]{32}', account), '账户配置错误')
    return boto3.client('s3', endpoint_url=f'https://{account}.r2.cloudflarestorage.com',
                        region_name='auto', aws_access_key_id=os.environ['R2_ACCESS_KEY_ID'],
                        aws_secret_access_key=os.environ['R2_SECRET_ACCESS_KEY'],
                        config=Config(signature_version='s3v4', max_pool_connections=20,
                                      request_checksum_calculation='when_required',
                                      retries={'mode': 'standard', 'max_attempts': 6}))


def put(client, key, body, **condition):
    client.put_object(Bucket=BUCKET, Key=key, Body=body,
                      ContentType='image/webp' if key.endswith('.webp') else 'application/json',
                      CacheControl=CURRENT if key == ENTRY else IMMUTABLE,
                      ContentMD5=base64.b64encode(hashlib.md5(body).digest()).decode(), **condition)
    # 新对象逐个读回比对；旧对象用 R2 单次 PUT 的 ETag 与长度复用。
    result = client.get_object(Bucket=BUCKET, Key=key)
    check(result['Body'].read() == body, f'读回校验失败 {key}')


def publish(client, raw, objects, promote, fetch=download):
    meta, fingerprint = signed(raw)
    seq = meta['sequence']
    check(objects.get(f'releases/data-{seq}/{ENTRY}') == raw, '缺少本次发布签名')
    existing = {}
    pages = client.get_paginator('list_objects_v2').paginate(Bucket=BUCKET)
    for page in pages:
        for row in page.get('Contents', []):
            key = row['Key']
            if key in objects or key == ENTRY:
                existing[key] = row
    condition = {'IfNoneMatch': '*'}
    if ENTRY in existing:
        current = client.get_object(Bucket=BUCKET, Key=ENTRY)
        old, previous = signed(current['Body'].read())
        condition = {'IfMatch': current['ETag']}
        if old['sequence'] == seq:
            check(previous == fingerprint, '同一序号对应不同签名内容')
            promote = False
        elif old['sequence'] > seq:
            check(not promote, '拒绝入口降级')
    missing = []
    for key, body in objects.items():
        if key not in existing:
            missing.append(key)
            continue
        row = existing[key]
        if row['ETag'].strip('"') != hashlib.md5(body).hexdigest() or row['Size'] != len(body):
            raise ValueError(f'已发布对象冲突 {key}')
    print(f'data-{seq} 共 {len(objects)} 个对象，需上传 {len(missing)} 个', flush=True)

    def upload(key):
        put(client, key, objects[key], IfNoneMatch='*')

    with ThreadPoolExecutor(max_workers=16) as pool:
        for i, _ in enumerate(pool.map(upload, missing), 1):
            if i % 1000 == 0:
                print(f'已验证 {i}/{len(missing)}', flush=True)
    if promote:
        latest = fetch(f'{BASE}/latest/download/{ENTRY}', 65536)
        check(signed(latest)[1] == fingerprint, '正式入口已变化，请重跑 latest')
        put(client, ENTRY, raw, **condition)
        print(f'入口已更新为 data-{seq}')
    else:
        print('已完成校验，保持当前入口')


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--tag', default='latest')
    parser.add_argument('--check-only', action='store_true')
    args = parser.parse_args()
    raw, objects = snapshot(args.tag)
    print(f'签名及内容通过校验，共 {len(objects)} 个对象', flush=True)
    if not args.check_only:
        publish(connect(), raw, objects, args.tag == 'latest')

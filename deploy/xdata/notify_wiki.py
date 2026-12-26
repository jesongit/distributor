"""Notify the website only when the signed data snapshot is available on R2."""
import base64
from http.client import HTTPSConnection, HTTPException
import json
import os
from pathlib import Path
import re
import subprocess
import sys

import push


class NotificationError(RuntimeError):
    pass


def request(host, path, token=None, event=None):
    # 固定 HTTPS 目标，不跟随重定向，不打印响应正文和请求头。
    connection = HTTPSConnection(host, timeout=20)
    try:
        headers = {'User-Agent': 'distributor-xdata', 'Cache-Control': 'no-cache'}
        if event is None:
            connection.request('GET', path, headers=headers)
        else:
            headers.update({'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json',
                            'Accept': 'application/vnd.github+json', 'X-GitHub-Api-Version': '2026-03-10'})
            connection.request('POST', path, json.dumps(event), headers)
        response = connection.getresponse()
        if response.status != (200 if event is None else 204):
            raise NotificationError(f'{host} 返回 HTTP {response.status}')
        if event is None:
            body = response.read(1048577)
            if len(body) > 1048576:
                raise ValueError('响应过大')
            return json.loads(body)
    finally:
        connection.close()


def target():
    index = json.loads(push.verify())
    catalog = Path(push.ROOT).parent / 'v2' / 'catalog.json'
    protocol = 1
    if catalog.is_file():
        envelope = json.loads(catalog.read_bytes())
        v2 = json.loads(base64.b64decode(envelope['payload'], validate=True))
        if any(p['id'] == 'data' for p in v2['projects']):
            if not push.enabled(envelope, 'data'):
                return
            index, protocol = v2, 2
    if protocol == 1 and not push.enabled(json.loads(Path(push.ROOT, 'nodes.json').read_bytes()), 'data'):
        return
    ref = next((p.get('latest') for p in index['projects'] if p['id'] == 'data' and p['enabled']), None)
    if ref is None:
        return
    version, revision = ref['version'], ref['revision']
    if (ref['project'] != 'data' or not re.fullmatch(r'data-[1-9][0-9]*', version)
            or type(revision) is not int or not 0 < revision < 2**53
            or int(version[5:]) >= 2**53 or not re.fullmatch(r'[a-f0-9]{64}', ref['sha256'])
            or ref['path'] != (f'projects/data/{version}/r{revision}.json' if protocol == 1
                               else f'projects/data/releases/{revision}.json')):
        raise ValueError('资料目标无效')
    if protocol == 2:
        ref = dict(ref, protocol=2)
    return ref


def notify(token, send=request, *, verify_notification=False):
    if not token:
        message = '未配置 PLANET_WIKI_DISPATCH_TOKEN 或 DISTRIBUTOR_TOKEN'
        if verify_notification:
            raise NotificationError(message)
        print(f'::warning::{message}，跳过星笺网站通知')
        return
    ref = target()
    if not ref:
        if verify_notification:
            raise NotificationError('xdata 未绑定已发布资料，无法验证通知')
        print('没有绑定到 xdata 的已发布资料，跳过通知')
        return
    if ref.get('protocol') == 2:
        data = send('r2.pid.im', '/v2/ready/data.json')
        node = data['node']
    else:
        status = send('r2.pid.im', '/status.json')
        data, node = status['projects']['data'], status['id']
    if (node != 'xdata' or type(data['revision']) is not int
            or any(data[k] != v for k, v in ref.items())):
        raise NotificationError('R2 公开状态与资料目标不符，未通知网站')
    current = send('xbgd.pid.im', '/data/manifest.json')['releaseSequence']
    if type(current) is not int or not 0 < current < 2**53:
        raise NotificationError('网站资料序号无效，未通知网站')
    sequence = int(ref['version'][5:])
    if verify_notification:
        if current != sequence:
            raise NotificationError(f'网站 data-{current} 与 R2 data-{sequence} 不同，取消同版通知验证')
        print(f'手动验证跨仓库授权，发送 data-{current} 同版通知')
    elif current >= sequence:
        print(f'网站已发布 data-{current}，无需通知')
        return
    payload = {key: ref[key] for key in ('version', 'revision', 'sha256')}
    if ref.get('protocol') == 2:
        payload.update(protocol=2, project='data')
    send('api.github.com', '/repos/jesongit/planet_wiki/dispatches', token,
         {'event_type': 'planet-data-ready', 'client_payload': payload})
    print(f"GitHub 已接收 {ref['version']} 通知，网站发布结果以线上清单为准")


def main():
    try:
        notify(os.environ.get('PLANET_WIKI_DISPATCH_TOKEN'),
               verify_notification=os.environ.get('VERIFY_NOTIFICATION') == 'true')
    except NotificationError as error:
        print(f'::error::{error}，下次 R2 同步时复查')
        return 1
    except (OSError, HTTPException, ValueError, KeyError, TypeError, subprocess.SubprocessError):
        print('::error::资料通知检查或请求失败，下次 R2 同步时复查')
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())

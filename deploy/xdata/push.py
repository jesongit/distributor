"""Start the signed R2 publisher without persisting credentials or passing them on argv."""
import base64
import json
import os
from pathlib import Path
import re
import subprocess
import sys

ROOT = 'out/snapshot/api/v1'
BIN = 'out/distributor'


def enabled(envelope):
    nodes = json.loads(base64.b64decode(envelope['payload'], validate=True))['nodes']
    matches = [node for node in nodes if node['id'] == 'xdata']
    if not matches:
        return False
    node, = matches
    if not node['enabled']:
        return False
    if node['type'] != 's3' or node['target'] != 'xdata' or node['endpoints'].get('dual') != 'https://r2.pid.im':
        raise ValueError('xdata 与固定存储目标不一致')
    return True


def target(env):
    account = env['R2_ACCOUNT_ID']
    if not re.fullmatch(r'[a-f0-9]{32}', account):
        raise ValueError('R2 账号格式错误')
    access, secret = env['R2_ACCESS_KEY_ID'], env['R2_SECRET_ACCESS_KEY']
    if not access or not secret:
        raise ValueError('缺少 R2 对象读写授权')
    return {'xdata': {
        'endpoint': f'https://{account}.r2.cloudflarestorage.com',
        'region': 'auto', 'bucket': 'planet-data', 'prefix': '',
        'access': access, 'secret': secret,
    }}


def sync(options, env):
    args = [BIN, 'push', '--node', 'xdata', '--out', ROOT]
    if options == ['--if-changed']:
        args.append('--if-changed')
    elif options:
        raise ValueError('不支持的参数')
    # Verify even when the node is absent. A damaged snapshot must never count as a skip.
    subprocess.run([BIN, 'verify-dist', '--out', ROOT], check=True, stdout=subprocess.DEVNULL,
                   env={'DIST_PUBLIC_KEYS': env['DIST_PUBLIC_KEYS']})
    if not enabled(json.loads(Path(ROOT, 'nodes.json').read_bytes())):
        print('签名目录未启用 xdata，跳过上传')
        return
    child = {k: env[k] for k in ('DIST_PUBLIC_KEYS', 'DIST_HOSTS')}
    child['DIST_TARGETS'] = json.dumps(target(env))
    os.execve(BIN, args, child)


if __name__ == '__main__':
    sync(sys.argv[1:], os.environ)

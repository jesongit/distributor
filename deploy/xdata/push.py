"""Start the signed R2 publisher without persisting credentials or passing them on argv."""
import json
import os
import re
import sys


def target(env):
    account = env['R2_ACCOUNT_ID']
    if not re.fullmatch(r'[a-f0-9]{32}', account):
        raise ValueError('R2 账号格式错误')
    access, secret = env['R2_ACCESS_KEY_ID'], env['R2_SECRET_ACCESS_KEY']
    if not access or not secret:
        raise ValueError('缺少 R2 对象读写授权')
    return {'xdata': {
        'endpoint': f'https://{account}.r2.cloudflarestorage.com',
        'region': 'auto', 'bucket': 'planet-data', 'prefix': 'distributor/',
        'access': access, 'secret': secret,
    }}


if __name__ == '__main__':
    env = dict(os.environ)
    env['DIST_TARGETS'] = json.dumps(target(env))
    for name in ['R2_ACCOUNT_ID', 'R2_ACCESS_KEY_ID', 'R2_SECRET_ACCESS_KEY']:
        del env[name]
    args = ['out/distributor', 'push', '--node', 'xdata', '--out', 'out/snapshot/api/v1']
    if sys.argv[1:] == ['--if-changed']:
        args.append('--if-changed')
    elif sys.argv[1:]:
        raise ValueError('不支持的参数')
    os.execve(args[0], args, env)

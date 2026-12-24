"""Notify the delegated R2 workflow using only the already verified snapshot."""
import base64
import json
import os
from pathlib import Path
import subprocess


def notify(nodes, project, env):
    if 'xdata' not in env.get('DIST_DELEGATED_NODES', '').split(','):
        return
    if not any(n['id'] == 'xdata' and n['enabled'] and n['type'] == 's3'
               and (not project or project in n['projects']) for n in nodes):
        return
    if not env.get('GH_TOKEN'):
        print('::warning::未配置 DIST_R2_TOKEN，R2 将按小时自动同步')
        return
    try:
        subprocess.run(['gh', 'workflow', 'run', 'distributor-r2.yml',
                        '--repo', 'jesongit/planet-data', '--ref', 'main'],
                       env=env, timeout=30, check=True)
    except subprocess.SubprocessError:
        print('::warning::未能确认 R2 任务已触发，请检查跨仓库授权。每小时同步仍然有效。')


if __name__ == '__main__':
    envelope = json.loads(Path('out/snapshot/api/v1/nodes.json').read_bytes())
    snapshot = json.loads(base64.b64decode(envelope['payload'], validate=True))
    notify(snapshot['nodes'], os.environ.get('PROJECT'), os.environ)

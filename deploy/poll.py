"""Compare public release tags with the signed index. Never fetch release assets."""
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

import yaml
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey


def api(path):
    result = subprocess.run(
        ['gh', 'api', '-H', 'Accept: application/vnd.github.raw+json', path],
        capture_output=True, timeout=30, check=True,
    )
    return json.loads(result.stdout)


def current_versions(repo, keys):
    try:
        index = api(f'repos/{repo}/contents/api/v2/catalog.json?ref=dist')
    except subprocess.CalledProcessError as exc:
        # The first v2 release is needed even if v1 already has this tag.
        if b'(HTTP 404)' in (exc.stderr or b''):
            return {}
        raise
    return versions(index, keys)


def versions(envelope, keys):
    payload = base64.b64decode(envelope['payload'], validate=True)
    signature = base64.b64decode(envelope['signature'], validate=True)
    for encoded in keys.split():
        key = base64.b64decode(encoded, validate=True)
        if hashlib.sha256(key).hexdigest()[:16] != envelope['key_id']:
            continue
        try:
            Ed25519PublicKey.from_public_bytes(key).verify(signature, payload)
        except InvalidSignature:
            continue
        doc = json.loads(payload)
        if doc.get('protocol') != 2 or doc.get('kind') != 'catalog':
            raise ValueError('目录协议错误')
        return {p['id']: (p.get('latest') or {}).get('version')
                for p in doc['projects'] if p['enabled']}
    raise ValueError('中心目录验签失败')


def check(projects, current, slow=False, fetch=api):
    changed, failed = [], []
    for project in projects:
        if not project['enabled'] or project.get('archived'):
            continue
        name, source = project['id'], project['source']
        if not re.fullmatch(r'[a-z][a-z0-9-]{0,47}', name):
            raise ValueError('项目标识无效')
        if source['type'] != 'github-release':
            # Preserve the original cadence for sources without a Release API.
            if slow:
                changed.append(name)
            continue
        if slow:
            continue
        tag = source.get('tag')
        if not tag:
            repo = source['repo']
            if not re.fullmatch(r'[\w.-]+/[\w.-]+', repo, re.ASCII) or '..' in repo.split('/'):
                raise ValueError('GitHub 仓库无效')
            try:
                release = fetch(f'repos/{repo}/releases/latest')
                tag = release['tag_name']
                if release['draft'] or release['prerelease'] or not re.fullmatch(
                        r'[A-Za-z0-9][A-Za-z0-9._+-]{0,95}', tag):
                    raise ValueError('无效的正式版')
            except (subprocess.SubprocessError, ValueError, KeyError, TypeError):
                failed.append(name)
                continue
        if current.get(name) != tag:
            changed.append(name)
    return changed, failed


def dispatch(repo, changed, failed):
    if changed:
        print('待检查并发布的项目', ', '.join(changed), flush=True)
        command = ['gh', 'workflow', 'run', 'publish.yml', '--repo', repo,
                   '--ref', 'main', '-f', 'action=check']
        if len(changed) == 1:
            command += ['-f', 'project=' + changed[0]]
        subprocess.run(command, timeout=30, check=True)
    elif not failed:
        print('没有待发布的项目，跳过构建和同步')
    if failed:
        print('::error::无法获取正式版，下轮重试 ' + ', '.join(failed))
        return 1
    return 0


if __name__ == '__main__':
    repo = os.environ['GITHUB_REPOSITORY']
    current = current_versions(repo, os.environ['DIST_PUBLIC_KEYS'])
    projects = [yaml.safe_load(p.read_text(encoding='utf-8'))
                for p in sorted(Path('registry/projects').glob('*.yaml'))]
    sys.exit(dispatch(repo, *check(projects, current, os.environ.get('SLOW') == 'true')))

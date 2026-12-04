"""Narrow, fail-closed update planning. No upstream code is imported."""
import base64
import datetime
import json
import os
import re
import subprocess
import tempfile
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

# The portapps build names the launcher after its platform. It is published under the name it
# has in the package, so a manual update needs no renaming.
BUILT = 'waterfox-portable-win64.exe'
LAUNCHER = 'waterfox-portable.exe'
SIGNATURE = LAUNCHER + '.sig'
# The launcher embeds this key and installs only a self-update signed with its private half.
PUBLIC_KEY = Path(__file__).resolve().parents[2] / 'launcher-signing-key.pub'


def version(value):
    if not isinstance(value, str) or not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:\.[0-9]+)?", value):
        raise ValueError("Invalid stable Waterfox version")
    parts = tuple(map(int, value.split('.')))
    if any(part > 65535 for part in parts):
        raise ValueError("Version component out of range")
    return parts + (0,) * (4 - len(parts))


def stable_release(data):
    if data.get('draft') is not False or data.get('prerelease') is not False:
        raise ValueError('Only stable upstream releases are allowed')
    value = data['tag_name']
    version(value)
    if data.get('html_url', '').lower() != f'https://github.com/browserworks/waterfox/releases/tag/{value}'.lower():
        raise ValueError('Unexpected upstream release source')
    return value


def property_value(text, key):
    matches = re.findall(r'^' + re.escape(key) + r'[ \t]*=[ \t]*(\S+)[ \t]*$', text, re.M)
    if len(matches) != 1:
        raise ValueError(f'Missing or duplicate property: {key}')
    return matches[0]


def update_properties(text, browser, revision):
    if version(browser) <= version(property_value(text, 'waterfox.version')):
        raise ValueError('Updates must increase the browser version')
    if not isinstance(revision, int) or revision <= int(property_value(text, 'app.release')) or revision > 65535:
        raise ValueError('Invalid package revision')
    for key, value in [('waterfox.version', browser), ('app.release', str(revision))]:
        text = re.sub(r'^' + re.escape(key) + r'[ \t]*=[ \t]*\S+[ \t]*$', key + ' = ' + value, text, flags=re.M)
    return text


def api(path, data=None, method=None):
    request = urllib.request.Request('https://api.github.com/' + path,
        data=json.dumps(data).encode() if data is not None else None,
        headers={'Authorization': 'Bearer ' + os.environ['GH_TOKEN'],
                 'Accept': 'application/vnd.github+json', 'Content-Type': 'application/json',
                 'X-GitHub-Api-Version': '2022-11-28'},
        method=method)
    with urllib.request.urlopen(request, timeout=60) as response:
        body = response.read()
        return json.loads(body) if body else None


def contents(repo, path, sha):
    data = api(f'repos/{repo}/contents/{path}?ref={sha}')
    return base64.b64decode(data['content']).decode().replace('\r\n', '\n')


def all_releases(repo):
    result = []
    page = 1
    while True:
        batch = api(f'repos/{repo}/releases?per_page=100&page={page}')
        result.extend(batch)
        if len(batch) < 100:
            return result
        page += 1


def optional_ref(repo, ref):
    try:
        return api(f'repos/{repo}/git/ref/{ref}')
    except urllib.error.HTTPError as error:
        if error.code != 404:
            raise
        error.close()
        return None


def output(values):
    with open(os.environ['GITHUB_OUTPUT'], 'a', encoding='utf-8') as stream:
        for key, value in values.items():
            stream.write(f'{key}={value}\n')


def signed_message(proof):
    """Bind the launcher to its release tag, so an older signed launcher cannot be offered as newer."""
    if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+-[0-9]+', proof['tag']):
        raise ValueError('Invalid release tag')
    return (proof['tag'] + ' ' + proof['hashes'][LAUNCHER]).encode()


def verify_signature(proof, signature, message_bytes=None):
    with tempfile.TemporaryDirectory() as folder:
        message, raw = Path(folder, 'message'), Path(folder, 'signature')
        message.write_bytes(message_bytes or signed_message(proof))
        try:
            raw.write_bytes(base64.b64decode(signature.strip(), validate=True))
            subprocess.run(['openssl', 'pkeyutl', '-verify', '-pubin', '-inkey', str(PUBLIC_KEY), '-rawin',
                            '-in', str(message), '-sigfile', str(raw)], check=True)
        except (ValueError, subprocess.CalledProcessError):
            raise ValueError('Launcher signature does not match') from None


def rename(folder):
    """Give the built launcher its published name, in the folder and in its checksum list.

    Verification and staging both start from the build artifact and change the same bytes,
    so the verified hashes describe exactly what is published.
    """
    entry = re.compile(b'  ' + re.escape(BUILT.encode()) + b'(?=\r?$)', re.MULTILINE)
    listed = (folder / 'checksums.txt').read_bytes()
    if not (folder / BUILT).is_file() or (folder / LAUNCHER).exists() or len(entry.findall(listed)) != 1:
        raise ValueError('Unexpected launcher artifact')
    (folder / BUILT).rename(folder / LAUNCHER)
    (folder / 'checksums.txt').write_bytes(entry.sub(b'  ' + LAUNCHER.encode(), listed))


def sign():
    """Sign this run's verified launcher. The job holds the key and no write access.

    Only a release candidate gets a launcher signature. Any other run signs a fixed text,
    which proves that the key still matches without signing a build that is never released.
    """
    proof = json.loads(Path('verified/verification.json').read_text())
    validate_proof(proof, proof.get('sha'), proof.get('tag'), proof.get('browser'))
    text = signed_message(proof) if os.environ.get('CANDIDATE') == 'true' else b'key self-test'
    with tempfile.TemporaryDirectory() as folder:
        key, message, raw = Path(folder, 'key'), Path(folder, 'message'), Path(folder, 'signature')
        key.write_text(os.environ['LAUNCHER_SIGNING_KEY'].strip() + '\n')
        message.write_bytes(text)
        subprocess.run(['openssl', 'pkeyutl', '-sign', '-inkey', str(key), '-rawin',
                        '-in', str(message), '-out', str(raw)], check=True)
        signature = base64.b64encode(raw.read_bytes()).decode()
    verify_signature(proof, signature, text)
    Path('signature').mkdir()
    Path('signature', SIGNATURE).write_text(signature + '\n')


def prepare():
    repo = os.environ['GITHUB_REPOSITORY']
    base = os.environ['GITHUB_SHA']
    text = Path('build.properties').read_text(encoding='utf-8')
    browser = property_value(text, 'waterfox.version')
    launcher = property_value(text, 'app.version')
    version(browser)
    if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+', launcher):
        raise ValueError('Invalid launcher version')
    revision = int(property_value(text, 'app.release'))
    if os.environ.get('VERIFY_ONLY') == 'true':
        output(dict(build='true', changed='false', sha=base, base=base,
                    tag=f'{launcher}-{revision}', browser=browser))
        return
    if os.environ['GITHUB_REF'] != 'refs/heads/master':
        raise ValueError('Updates can only start on master')
    if api(f'repos/{repo}/git/ref/heads/master')['object']['sha'] != base:
        raise ValueError('Master changed; retry with the current revision')
    latest = stable_release(api('repos/BrowserWorks/Waterfox/releases/latest'))
    releases = all_releases(repo)
    marker = f'Waterfox bootstrap: {latest}'
    matching_releases = [release for release in releases if marker in (release.get('body') or '').splitlines()]
    # Checked before the no-update exit: a merged candidate whose publication failed must stay visible.
    if any(release.get('draft') for release in matching_releases):
        raise ValueError('Unpublished candidate exists; inspect the failed release run')
    if matching_releases or version(latest) <= version(browser):
        output(dict(build='false', changed='false'))
        return
    for release in releases:
        match = re.fullmatch(re.escape(launcher) + r'-(\d+)', release['tag_name'])
        if match:
            revision = max(revision, int(match[1]))
    revision += 1
    updated = update_properties(text, latest, revision)
    tag = f'{launcher}-{revision}'
    branch = f'automation/waterfox-{latest}'
    if optional_ref(repo, 'tags/' + tag):
        raise ValueError('Release tag already exists; never reuse tags')
    # An existing branch is deliberately never overwritten, even after a failed run.
    try:
        api(f'repos/{repo}/git/ref/heads/{branch}')
    except urllib.error.HTTPError as error:
        if error.code != 404:
            raise
        error.close()
    else:
        raise ValueError('Candidate branch already exists; inspect the previous run')
    commit = api(f'repos/{repo}/git/commits/{base}')
    changelog = Path('CHANGELOG.md').read_text(encoding='utf-8')
    changelog = release_changelog(changelog, tag, marker)
    tree = api(f'repos/{repo}/git/trees', {'base_tree': commit['tree']['sha'], 'tree': [
        {'path': 'build.properties', 'mode': '100644', 'type': 'blob', 'content': updated},
        {'path': 'CHANGELOG.md', 'mode': '100644', 'type': 'blob', 'content': changelog}]})
    candidate = api(f'repos/{repo}/git/commits', {'message': f'Update Waterfox bootstrap to {latest}',
                    'tree': tree['sha'], 'parents': [base]})
    api(f'repos/{repo}/git/refs', {'ref': f'refs/heads/{branch}', 'sha': candidate['sha']})
    output(dict(build='true', changed='true', sha=candidate['sha'], base=base,
                tag=tag, browser=latest, branch=branch))


def release_changelog(changelog, tag, marker):
    """Add the release entry. Changes waiting under "Unreleased" ship with this release."""
    heading = f'# Changelog\n\n## {tag} ({datetime.date.today().isoformat()})\n\n* {marker}.'
    if changelog.startswith('# Changelog\n\n## Unreleased\n\n'):
        return changelog.replace('# Changelog\n\n## Unreleased\n', heading, 1)
    return changelog.replace('# Changelog\n\n', heading + ' Launcher code and privacy defaults are unchanged.\n\n', 1)


def draft():
    repo = os.environ['GITHUB_REPOSITORY']
    sha, base = os.environ['CANDIDATE_SHA'], os.environ['BASE_SHA']
    tag, browser = os.environ['RELEASE_TAG'], os.environ['BROWSER_VERSION']
    branch = 'automation/waterfox-' + browser
    version(browser)
    if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+-[0-9]+', tag):
        raise ValueError('Invalid release tag')
    if api(f'repos/{repo}/git/ref/heads/master')['object']['sha'] != base:
        raise ValueError('Master changed during validation; refuse stale draft')
    if api(f'repos/{repo}/git/ref/heads/{branch}')['object']['sha'] != sha:
        raise ValueError('Candidate branch changed')
    if optional_ref(repo, 'tags/' + tag):
        raise ValueError('Release tag already exists; refuse to overwrite')
    diff = api(f'repos/{repo}/compare/{base}...{sha}')
    if diff['ahead_by'] != 1 or diff['behind_by'] != 0 or {f['filename'] for f in diff['files']} != {'build.properties', 'CHANGELOG.md'}:
        raise ValueError('Candidate contains unexpected changes')
    old = contents(repo, 'build.properties', base)
    if contents(repo, 'build.properties', sha) != update_properties(old, browser, int(tag.rsplit('-', 1)[1])):
        raise ValueError('Candidate properties differ from the allowed update')
    if property_value(old, 'app.version') != tag.rsplit('-', 1)[0]:
        raise ValueError('Launcher version changed')
    require_base_checks(repo, base)
    proof = json.loads(Path('verified/verification.json').read_text())
    validate_proof(proof, sha, tag, browser)
    files = Path('release')
    rename(files)
    signature = Path('signature', SIGNATURE)
    verify_signature(proof, signature.read_text())
    import hashlib
    if {p.name for p in files.iterdir()} != set(proof['hashes']):
        raise ValueError('Unexpected release files')
    for name, digest in proof['hashes'].items():
        if hashlib.sha256((files / name).read_bytes()).hexdigest() != digest:
            raise ValueError('Release artifact changed after verification')
    notes = (f'Waterfox bootstrap: {browser}\n\n'
             f'Validated candidate `{sha}` from base `{base}`.\n'
             f'Build and verification: https://github.com/{repo}/actions/runs/{os.environ["GITHUB_RUN_ID"]}\n\n'
             'Windows signature, archive integrity, SHA256 hashes, fresh and existing portable profile starts passed. '
             'Browser self-updates and privacy defaults are retained.\n\n'
             'Merged and published only after all required validation stages pass.\n')
    # gh creates a draft and uploads the exact files verified above. Never clobber assets.
    Path('release-notes.md').write_text(notes, encoding='utf-8')
    subprocess.run(['gh', 'release', 'create', tag, *map(str, sorted(files.iterdir())), str(signature),
        '--repo', repo, '--target', sha, '--title', tag, '--draft',
        '--notes-file', 'release-notes.md'], check=True)


def require_base_checks(repo, base):
    # Asked per name: the commit collects check runs from every daily run, so one page is not enough.
    for name in ('Analyze (go)', 'Analyze (actions)', 'run / zizmor'):
        latest = api(f'repos/{repo}/commits/{base}/check-runs?check_name={urllib.parse.quote(name)}')['check_runs']
        if not latest or latest[0]['conclusion'] != 'success' or latest[0]['app']['slug'] != 'github-actions':
            raise ValueError(f'Trusted base security check not successful: {name}')


def validate_proof(proof, sha, tag, browser):
    if proof.get('sha') != sha or proof.get('tag') != tag or proof.get('browser') != browser:
        raise ValueError('Verification belongs to another candidate')
    expected = {'checksums.txt', f'WaterfoxSetup-{browser}.exe',
                f'waterfox-portable-win64-{tag}-setup.exe', f'waterfox-portable-win64-{tag}.7z', LAUNCHER}
    if set(proof.get('hashes', {})) != expected or any(not re.fullmatch(r'[a-f0-9]{64}', value) for value in proof['hashes'].values()):
        raise ValueError('Invalid verification file manifest')


def propose():
    """Stage this run's verified candidate as a private draft and open its pull request.

    Draft validation checks the exact allowed diff, base security checks and package proof
    before the pull request exists. Merging and publishing happen later in publish().
    """
    draft()
    repo = os.environ['GITHUB_REPOSITORY']
    sha = os.environ['CANDIDATE_SHA']
    browser = os.environ['BROWSER_VERSION']
    branch = 'automation/waterfox-' + browser
    api(f'repos/{repo}/statuses/{sha}', {'state': 'success', 'context': 'waterfox/verified-update',
        'description': 'Signed package, profile and safety validation passed',
        'target_url': f'https://github.com/{repo}/actions/runs/{os.environ["GITHUB_RUN_ID"]}'})
    pulls = api(f'repos/{repo}/pulls?state=open&base=master&head={repo.split("/")[0]}:{branch}')
    if not pulls:
        pulls = [api(f'repos/{repo}/pulls', {'title': f'Update Waterfox bootstrap to {browser}',
            'head': branch, 'base': 'master',
            'body': f'Automated version-only update. All package and safety tests passed in https://github.com/{repo}/actions/runs/{os.environ["GITHUB_RUN_ID"]}. No launcher code or workflow changes.'})]
    if (len(pulls) != 1 or pulls[0]['head']['sha'] != sha or pulls[0]['base']['ref'] != 'master'
            or pulls[0]['head']['repo']['full_name'].lower() != repo.lower()
            or pulls[0]['base']['repo']['full_name'].lower() != repo.lower()):
        raise ValueError('PR does not identify the exact verified candidate')


def merge_candidate(repo, number, sha, base):
    """Merge only the exact verified candidate onto its exact verified base, never approve a review."""
    # GitHub computes mergeability asynchronously after PR creation.
    import time
    for attempt in range(15):
        current = api(f'repos/{repo}/pulls/{number}')
        if current['head']['sha'] != sha:
            raise ValueError('PR head changed while waiting for mergeability')
        if current.get('mergeable') is True:
            break
        if current.get('mergeable') is False:
            raise ValueError('Candidate has a merge conflict')
        time.sleep(2)
    else:
        raise ValueError('GitHub did not confirm candidate mergeability in time')
    if api(f'repos/{repo}/git/ref/heads/master')['object']['sha'] != base:
        raise ValueError('Master changed since validation; discard this candidate')
    result = api(f'repos/{repo}/pulls/{number}/merge', {'sha': sha, 'merge_method': 'merge'}, method='PUT')
    if result.get('merged') is not True:
        raise ValueError('Candidate PR was not merged')
    return result['sha']


def publish():
    """Merge the exact verified candidate, then publish only its verified files."""
    repo, tag = os.environ['GITHUB_REPOSITORY'], os.environ['RELEASE_TAG']
    run_id = os.environ['BUILD_RUN_ID']
    if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+-[0-9]+', tag) or not re.fullmatch(r'[0-9]+', run_id):
        raise ValueError('Invalid release input')
    run = api(f'repos/{repo}/actions/runs/{run_id}')
    if (run['path'] != '.github/workflows/daily-waterfox.yml'
            or run['head_branch'] != 'master' or run['event'] not in ('schedule', 'workflow_dispatch')
            or run['head_repository']['full_name'].lower() != repo.lower()):
        raise ValueError('Not a successful trusted daily update run')
    if run['conclusion'] not in ('success', 'failure'):
        raise ValueError('Originating run must have finished')
    jobs = api(f'repos/{repo}/actions/runs/{run_id}/jobs?per_page=100')['jobs']
    for name in ('test', 'prepare', 'build / build', 'build / release', 'verify', 'sign'):
        matching = [job for job in jobs if job['name'] == name]
        if not matching or any(job['conclusion'] != 'success' for job in matching):
            raise ValueError(f'Required validation stage did not succeed: {name}')
    subprocess.run(['gh', 'run', 'download', run_id, '--repo', repo,
                    '--name', 'verified-waterfox', '--dir', 'verified'], check=True)
    proof = json.loads(Path('verified/verification.json').read_text())
    validate_proof(proof, proof['sha'], tag, proof['browser'])
    if not re.fullmatch(r'[a-f0-9]{40}', proof['sha']):
        raise ValueError('Invalid candidate SHA')
    version(proof['browser'])
    candidate = api(f'repos/{repo}/git/commits/{proof["sha"]}')
    if [parent['sha'] for parent in candidate['parents']] != [run['head_sha']]:
        raise ValueError('Candidate not derived from verified run base')
    props = contents(repo, 'build.properties', proof['sha'])
    if (property_value(props, 'waterfox.version') != proof['browser']
            or property_value(props, 'app.version') + '-' + property_value(props, 'app.release') != tag):
        raise ValueError('Release metadata mismatch')
    # Drafts may not have a git tag yet; the published-by-tag endpoint is unsuitable.
    matching = [release for release in all_releases(repo) if release['tag_name'] == tag]
    if len(matching) != 1:
        raise ValueError('Expected exactly one draft release')
    release = matching[0]
    if release['draft'] is not True or release['target_commitish'] != proof['sha']:
        raise ValueError('Not the verified draft release')
    if {asset['name'] for asset in release['assets']} != set(proof['hashes']) | {SIGNATURE}:
        raise ValueError('Release asset set changed')
    for asset in release['assets']:
        if asset['state'] != 'uploaded' or asset['name'] != SIGNATURE and asset.get('digest') != 'sha256:' + proof['hashes'][asset['name']]:
            raise ValueError('Release asset digest changed')
    subprocess.run(['gh', 'release', 'download', tag, '--repo', repo, '--pattern', SIGNATURE, '--dir', 'signature'], check=True)
    verify_signature(proof, Path('signature', SIGNATURE).read_text())
    existing_tag = optional_ref(repo, 'tags/' + tag)
    if existing_tag and (existing_tag['object']['type'] != 'commit' or existing_tag['object']['sha'] != proof['sha']):
        raise ValueError('Existing tag does not identify the verified candidate')
    # Every check on the draft passed; only now touch master. The commit-to-PR association
    # lags behind a merge, the PR list by head branch does not.
    pulls = [pr for pr in api(f'repos/{repo}/pulls?state=all&base=master'
                              f'&head={repo.split("/")[0]}:automation/waterfox-{proof["browser"]}')
             if pr['head']['sha'] == proof['sha'] and pr['base']['ref'] == 'master'
             and pr['base']['repo']['full_name'].lower() == repo.lower()]
    merged = [pr['merge_commit_sha'] for pr in pulls if pr['merged_at']]
    waiting = [pr['number'] for pr in pulls if pr['state'] == 'open']
    if not merged and len(waiting) != 1:
        raise ValueError('No pull request identifies the exact candidate')
    merge = api(f'repos/{repo}/git/commits/'
                + (merged[0] if merged else merge_candidate(repo, waiting[0], proof['sha'], run['head_sha'])))
    if merge['tree']['sha'] != candidate['tree']['sha'] or proof['sha'] not in [parent['sha'] for parent in merge['parents']]:
        raise ValueError('Merged tree differs from the tested candidate; refuse publication')
    api(f'repos/{repo}/releases/{release["id"]}', {'draft': False, 'make_latest': 'true'}, method='PATCH')


if __name__ == '__main__':
    import sys
    {'prepare': prepare, 'rename': lambda: rename(Path(sys.argv[2])), 'sign': sign, 'propose': propose, 'publish': publish}[sys.argv[1]]()

import copy
import base64
import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
from urllib.error import HTTPError
import waterfox_update as update

PROPS = 'app.version = 1.0.1\napp.release = 2\nwaterfox.version = 6.7.6\ncore.dir = ../portapps\n'
RELEASE = dict(tag_name='6.7.7', draft=False, prerelease=False, html_url='https://github.com/BrowserWorks/waterfox/releases/tag/6.7.7')


class UpdateTests(unittest.TestCase):
    def test_stable_source_and_version(self):
        self.assertEqual(update.stable_release(RELEASE), '6.7.7')
        for changes in [dict(draft=True), dict(prerelease=True), dict(html_url='https://example.com/6.7.7'), dict(tag_name='6.7.7\ncontents=write')]:
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                update.stable_release(dict(RELEASE, **changes))

    def test_versions_reject_untrusted_input(self):
        for value in ['', 'v6.7.7', '6.7.7-beta', '../6.7.7', '6.7.7;echo x', '6.7.7\n', '999999.0.0', None]:
            with self.subTest(value=value), self.assertRaises(ValueError):
                update.version(value)
        self.assertGreater(update.version('6.10.0'), update.version('6.9.9'))
        self.assertEqual(update.version('6.7.7'), update.version('6.7.7.0'))

    def test_only_allowed_properties_change(self):
        self.assertEqual(update.update_properties(PROPS, '6.7.7', 3), PROPS.replace('app.release = 2', 'app.release = 3').replace('waterfox.version = 6.7.6', 'waterfox.version = 6.7.7'))

    def test_downgrades_duplicates_and_bad_revision_fail(self):
        for browser, revision in [('6.7.6', 3), ('6.7.5', 3), ('6.7.7', 2), ('6.7.7', 65536)]:
            with self.subTest(browser=browser, revision=revision), self.assertRaises(ValueError):
                update.update_properties(PROPS, browser, revision)
        with self.assertRaises(ValueError):
            update.update_properties(PROPS + 'waterfox.version = 6.7.6\n', '6.7.7', 3)

    def test_wrong_artifact_identity_or_manifest_fails(self):
        tag, browser, sha = '1.0.1-3', '6.7.7', 'a' * 40
        names = ['checksums.txt', f'WaterfoxSetup-{browser}.exe', f'waterfox-portable-win64-{tag}-setup.exe', f'waterfox-portable-win64-{tag}.7z', 'waterfox-portable.exe']
        proof = dict(tag=tag, browser=browser, sha=sha, hashes={name: 'b' * 64 for name in names})
        update.validate_proof(proof, sha, tag, browser)
        for field in ['sha', 'tag', 'browser']:
            bad = copy.deepcopy(proof)
            bad[field] = 'unexpected'
            with self.assertRaises(ValueError):
                update.validate_proof(bad, sha, tag, browser)
        for name, digest in [('../evil.exe', 'b' * 64), ('checksums.txt', 'not-a-hash')]:
            bad = copy.deepcopy(proof)
            bad['hashes'][name] = digest
            with self.assertRaises(ValueError):
                update.validate_proof(bad, sha, tag, browser)

    def run_prepare(self, responses, verify=False):
        with tempfile.TemporaryDirectory() as folder:
            previous = Path.cwd()
            try:
                os.chdir(folder)
                Path('build.properties').write_text(PROPS)
                with patch.dict(os.environ, GITHUB_REPOSITORY='owner/repo', GITHUB_SHA='a' * 40, GITHUB_REF='refs/heads/master', VERIFY_ONLY=str(verify).lower()), patch.object(update, 'api', side_effect=responses) as api, patch.object(update, 'output') as output:
                    update.prepare()
                    self.assertEqual(Path('build.properties').read_text(), PROPS)
                    return api.call_count, output.call_args.args[0]
            finally:
                os.chdir(previous)

    def test_verify_only_never_calls_api_or_writes_candidate(self):
        calls, result = self.run_prepare([], verify=True)
        self.assertEqual(calls, 0)
        self.assertEqual(result['changed'], 'false')

    def test_no_update_is_noop(self):
        release = dict(RELEASE, tag_name='6.7.6', html_url='https://github.com/BrowserWorks/waterfox/releases/tag/6.7.6')
        calls, result = self.run_prepare([{'object': {'sha': 'a' * 40}}, release, []])
        self.assertEqual(calls, 3)
        self.assertEqual(result['build'], 'false')

    def test_merged_but_unpublished_candidate_requires_attention(self):
        release = dict(RELEASE, tag_name='6.7.6', html_url='https://github.com/BrowserWorks/waterfox/releases/tag/6.7.6')
        with self.assertRaisesRegex(ValueError, 'Unpublished candidate'):
            self.run_prepare([{'object': {'sha': 'a' * 40}}, release, [{'body': 'Waterfox bootstrap: 6.7.6', 'draft': True}]])

    def test_duplicate_published_release_is_noop(self):
        calls, result = self.run_prepare([{'object': {'sha': 'a' * 40}}, RELEASE, [{'body': 'Waterfox bootstrap: 6.7.7'}]])
        self.assertEqual(result['build'], 'false')
        self.assertEqual(calls, 3)

    def test_unpublished_candidate_requires_attention(self):
        with self.assertRaisesRegex(ValueError, 'Unpublished candidate'):
            self.run_prepare([{'object': {'sha': 'a' * 40}}, RELEASE, [{'body': 'Waterfox bootstrap: 6.7.7', 'draft': True}]])

    def test_stale_master_fails_before_mutation(self):
        with self.assertRaises(ValueError):
            self.run_prepare([{'object': {'sha': 'b' * 40}}])

    def test_existing_tag_is_never_reused(self):
        with self.assertRaisesRegex(ValueError, 'tag already exists'):
            self.run_prepare([{'object': {'sha': 'a' * 40}}, RELEASE, [], {'object': {'sha': 'b' * 40}}])

    def test_publisher_rejects_foreign_run_before_download(self):
        run = dict(path='.github/workflows/build.yml', conclusion='success', head_branch='master', event='push', head_repository={'full_name': 'owner/repo'})
        with patch.dict(os.environ, GITHUB_REPOSITORY='owner/repo', RELEASE_TAG='1.0.1-3', BUILD_RUN_ID='123'), patch.object(update, 'api', return_value=run), self.assertRaises(ValueError):
            update.publish()

    def test_new_candidate_has_only_allowed_changes(self):
        responses = [{'object': {'sha': 'a' * 40}}, RELEASE,
                     [{'tag_name': '1.0.1-8', 'body': ''}],
                     HTTPError('test', 404, 'missing', {}, None),
                     HTTPError('test', 404, 'missing', {}, None),
                     {'tree': {'sha': 'tree-base'}}, {'sha': 'tree-new'},
                     {'sha': 'c' * 40}, {}]
        with tempfile.TemporaryDirectory() as folder:
            previous = Path.cwd()
            try:
                os.chdir(folder)
                Path('build.properties').write_text(PROPS)
                Path('CHANGELOG.md').write_text('# Changelog\n\nOld entries\n')
                with patch.dict(os.environ, GITHUB_REPOSITORY='owner/repo', GITHUB_SHA='a' * 40, GITHUB_REF='refs/heads/master', VERIFY_ONLY='false'), patch.object(update, 'api', side_effect=responses) as api, patch.object(update, 'output') as output:
                    update.prepare()
                    tree = api.call_args_list[6].args[1]['tree']
                    self.assertEqual({file['path'] for file in tree}, {'build.properties', 'CHANGELOG.md'})
                    self.assertEqual(tree[0]['content'], update.update_properties(PROPS, '6.7.7', 9))
                    self.assertEqual(output.call_args.args[0]['tag'], '1.0.1-9')
                    self.assertEqual(api.call_args_list[7].args[1]['parents'], ['a' * 40])
            finally:
                os.chdir(previous)

    def test_unreleased_changes_ship_with_the_release(self):
        with patch.object(update.datetime, 'date') as date:
            date.today.return_value.isoformat.return_value = '2026-01-02'
            self.assertEqual(update.release_changelog('# Changelog\n\n## Unreleased\n\n* New launcher.\n\n## 1.0.1-2\n', '1.0.1-3', 'Waterfox bootstrap: 6.7.7'),
                             '# Changelog\n\n## 1.0.1-3 (2026-01-02)\n\n* Waterfox bootstrap: 6.7.7.\n* New launcher.\n\n## 1.0.1-2\n')
            self.assertEqual(update.release_changelog('# Changelog\n\n## 1.0.1-2\n', '1.0.1-3', 'Waterfox bootstrap: 6.7.7'),
                             '# Changelog\n\n## 1.0.1-3 (2026-01-02)\n\n* Waterfox bootstrap: 6.7.7. Launcher code and privacy defaults are unchanged.\n\n## 1.0.1-2\n')

    @unittest.skipUnless(shutil.which('openssl') and subprocess.run(['openssl', 'version'], capture_output=True, text=True).stdout.startswith('OpenSSL 3'), 'needs OpenSSL 3')
    def test_launcher_is_signed_and_a_changed_one_is_rejected(self):
        tag, browser = '1.0.1-3', '6.7.7'
        names = ['checksums.txt', f'WaterfoxSetup-{browser}.exe', f'waterfox-portable-win64-{tag}-setup.exe', f'waterfox-portable-win64-{tag}.7z', update.LAUNCHER]
        proof = dict(sha='c' * 40, tag=tag, browser=browser, hashes={name: 'd' * 64 for name in names})
        with tempfile.TemporaryDirectory() as folder:
            previous = Path.cwd()
            try:
                os.chdir(folder)
                key = subprocess.run(['openssl', 'genpkey', '-algorithm', 'ed25519'], capture_output=True, text=True, check=True).stdout
                subprocess.run(['openssl', 'pkey', '-pubout', '-out', 'public.pem'], input=key, text=True, check=True)
                Path('verified').mkdir()
                Path('verified/verification.json').write_text(json.dumps(proof))
                with patch.dict(os.environ, LAUNCHER_SIGNING_KEY=key, CANDIDATE='false'), patch.object(update, 'PUBLIC_KEY', Path('public.pem').resolve()):
                    update.sign()
                    with self.assertRaisesRegex(ValueError, 'signature does not match'):
                        update.verify_signature(proof, Path('signature', update.SIGNATURE).read_text())
                    shutil.rmtree('signature')
                with patch.dict(os.environ, LAUNCHER_SIGNING_KEY=key, CANDIDATE='true'), patch.object(update, 'PUBLIC_KEY', Path('public.pem').resolve()):
                    update.sign()
                    signature = Path('signature', update.SIGNATURE).read_text()
                    update.verify_signature(proof, signature)
                    for changed in (dict(proof, tag='1.0.1-4'), dict(proof, hashes=dict(proof['hashes'], **{update.LAUNCHER: 'e' * 64}))):
                        with self.assertRaisesRegex(ValueError, 'signature does not match'):
                            update.verify_signature(changed, signature)
                subprocess.run(['openssl', 'genpkey', '-algorithm', 'ed25519', '-out', 'other.pem'], check=True)
                subprocess.run(['openssl', 'pkey', '-in', 'other.pem', '-pubout', '-out', 'other-public.pem'], check=True)
                shutil.rmtree('signature')
                with patch.dict(os.environ, LAUNCHER_SIGNING_KEY=key, CANDIDATE='true'), patch.object(update, 'PUBLIC_KEY', Path('other-public.pem').resolve()), self.assertRaisesRegex(ValueError, 'signature does not match'):
                    update.sign()
                self.assertFalse(Path('signature').exists())
            finally:
                os.chdir(previous)

    def test_built_launcher_gets_its_published_name(self):
        end = bytes([13, 10])
        with tempfile.TemporaryDirectory() as folder:
            folder = Path(folder)
            (folder / update.BUILT).write_bytes(b'launcher')
            (folder / 'checksums.txt').write_bytes(b'aa  waterfox-portable-win64-1.0.1-3.7z' + end + b'bb  waterfox-portable-win64.exe' + end)
            update.rename(folder)
            self.assertEqual({path.name for path in folder.iterdir()}, {'checksums.txt', update.LAUNCHER})
            self.assertEqual((folder / update.LAUNCHER).read_bytes(), b'launcher')
            self.assertEqual((folder / 'checksums.txt').read_bytes(), b'aa  waterfox-portable-win64-1.0.1-3.7z' + end + b'bb  waterfox-portable.exe' + end)
            # Never twice, and never over a file that is already there.
            with self.assertRaisesRegex(ValueError, 'Unexpected launcher artifact'):
                update.rename(folder)
            # Only the line of the launcher itself counts.
            (folder / update.LAUNCHER).rename(folder / update.BUILT)
            (folder / 'checksums.txt').write_bytes(b'bb  waterfox-portable-win64.exe.sig' + end)
            with self.assertRaisesRegex(ValueError, 'Unexpected launcher artifact'):
                update.rename(folder)

    def publish_fixture(self, state='merged', mutate=None, raises=None):
        sha, tag, browser = 'c' * 40, '1.0.1-3', '6.7.7'
        names = ['checksums.txt', f'WaterfoxSetup-{browser}.exe', f'waterfox-portable-win64-{tag}-setup.exe', f'waterfox-portable-win64-{tag}.7z', 'waterfox-portable.exe']
        proof = dict(sha=sha, tag=tag, browser=browser, hashes={name: 'd' * 64 for name in names})
        pr = dict(number=7, state='closed' if state == 'merged' else state, merged_at='now' if state == 'merged' else None, merge_commit_sha='e' * 40,
                  mergeable=True, head={'sha': sha}, base={'ref': 'master', 'repo': {'full_name': 'owner/repo'}})
        r = dict(run=dict(path='.github/workflows/daily-waterfox.yml', conclusion='success', head_branch='master', event='schedule', head_repository={'full_name': 'owner/repo'}, head_sha='a' * 40),
                 jobs={'jobs': [dict(name=name, conclusion='success') for name in ('test', 'prepare', 'build / build', 'build / release', 'verify', 'sign')]},
                 candidate={'parents': [{'sha': 'a' * 40}], 'tree': {'sha': 'tree'}},
                 props={'content': base64.b64encode(update.update_properties(PROPS, browser, 3).encode()).decode()},
                 releases=[dict(id=123, tag_name=tag, draft=True, target_commitish=sha, assets=[dict(name=name, state='uploaded', digest='sha256:' + 'd' * 64) for name in names + [update.SIGNATURE]])],
                 tag=HTTPError('test', 404, 'missing', {}, None),
                 pulls=[pr], mergeable=dict(pr), master={'object': {'sha': 'a' * 40}}, merge={'merged': True, 'sha': 'e' * 40},
                 commit={'tree': {'sha': 'tree'}, 'parents': [{'sha': 'a' * 40}, {'sha': sha}]}, done={}, signature='AAAA\n')
        if mutate:
            mutate(r)
        order = ['run', 'jobs', 'candidate', 'props', 'releases', 'tag', 'pulls'] + ([] if state == 'merged' else ['mergeable', 'master', 'merge']) + ['commit', 'done']
        with tempfile.TemporaryDirectory() as folder:
            previous = Path.cwd()
            try:
                os.chdir(folder)
                Path('verified').mkdir()
                Path('verified/verification.json').write_text(json.dumps(proof))
                Path('signature').mkdir()
                Path('signature', update.SIGNATURE).write_text(r['signature'])
                with patch.dict(os.environ, GITHUB_REPOSITORY='owner/repo', RELEASE_TAG=tag, BUILD_RUN_ID='123'), patch.object(update, 'api', side_effect=[r[key] for key in order]) as api, patch('subprocess.run'), patch('time.sleep'):
                    if raises:
                        with self.assertRaisesRegex(ValueError, raises):
                            update.publish()
                        self.assertFalse(any(call.kwargs.get('method') == 'PATCH' for call in api.call_args_list))
                    else:
                        update.publish()
                        self.assertEqual(api.call_args_list[6].args[0], 'repos/owner/repo/pulls?state=all&base=master&head=owner:automation/waterfox-6.7.7')
                        self.assertEqual(api.call_args_list[-2].args[0], 'repos/owner/repo/git/commits/' + 'e' * 40)
                        self.assertEqual(api.call_args.kwargs['method'], 'PATCH')
                        self.assertEqual(api.call_args.args[1]['draft'], False)
                    self.assertFalse(any('/reviews' in call.args[0] for call in api.call_args_list))
                    return [call for call in api.call_args_list if call.kwargs.get('method') == 'PUT']
            finally:
                os.chdir(previous)

    def test_merged_verified_draft_is_published_without_second_merge(self):
        self.assertEqual(self.publish_fixture(), [])

    def test_open_candidate_is_merged_by_exact_head_then_published(self):
        merges = self.publish_fixture(state='open')
        self.assertEqual(len(merges), 1)
        self.assertEqual(merges[0].args[0], 'repos/owner/repo/pulls/7/merge')
        self.assertEqual(merges[0].args[1], {'sha': 'c' * 40, 'merge_method': 'merge'})

    def test_pending_mergeability_is_retried(self):
        sha = 'c' * 40
        pr = dict(number=7, mergeable=True, head={'sha': sha})
        responses = [dict(pr, mergeable=None), pr, {'object': {'sha': 'a' * 40}}, {'merged': True, 'sha': 'e' * 40}]
        with patch.object(update, 'api', side_effect=responses) as api, patch('time.sleep'):
            self.assertEqual(update.merge_candidate('owner/repo', 7, sha, 'a' * 40), 'e' * 40)
            self.assertEqual(api.call_count, 4)

    def test_mergeability_timeout_stops_release(self):
        pr = dict(number=7, mergeable=None, head={'sha': 'c' * 40})
        with patch.object(update, 'api', side_effect=[pr] * 15) as api, patch('time.sleep'), self.assertRaisesRegex(ValueError, 'in time'):
            update.merge_candidate('owner/repo', 7, 'c' * 40, 'a' * 40)

    def test_gates_that_stop_before_the_merge(self):
        cases = {
            'must have finished': lambda r: r['run'].update(conclusion=None),
            'trusted daily update run': lambda r: r['run'].update(event='pull_request'),
            'validation stage did not succeed': lambda r: r['jobs']['jobs'][4].update(conclusion='failure'),
            'not derived from verified run base': lambda r: r['candidate'].update(parents=[{'sha': 'b' * 40}]),
            'metadata mismatch': lambda r: r['props'].update(content=base64.b64encode(update.update_properties(PROPS, '6.7.7', 4).encode()).decode()),
            'exactly one draft': lambda r: r['releases'].clear(),
            'Not the verified draft': lambda r: r['releases'][0].update(draft=False),
            'Not the verified draft release': lambda r: r['releases'][0].update(target_commitish='d' * 40),
            'asset set changed': lambda r: r['releases'][0]['assets'].pop(),
            'Release asset set changed': lambda r: r['releases'][0]['assets'].pop(0),
            'signature does not match': lambda r: r.update(signature='not base64'),
            'digest changed': lambda r: r['releases'][0]['assets'][0].update(digest='sha256:' + 'e' * 64),
            'No pull request identifies': lambda r: r['pulls'][0].update(head={'sha': 'd' * 40}),
            'No pull request identifies the exact': lambda r: r['pulls'][0].update(base={'ref': 'other', 'repo': {'full_name': 'owner/repo'}}),
            'No pull request identifies the exact candidate': lambda r: r['pulls'][0].update(state='closed'),
            'head changed while waiting': lambda r: r['mergeable'].update(head={'sha': 'd' * 40}),
            'merge conflict': lambda r: r['mergeable'].update(mergeable=False),
            'Master changed since validation': lambda r: r['master'].update(object={'sha': 'b' * 40}),
        }
        for message, mutate in cases.items():
            with self.subTest(message=message):
                self.assertEqual(self.publish_fixture(state='open', mutate=mutate, raises=message), [])

    def test_gates_after_the_merge_block_publication(self):
        cases = {
            'not merged': lambda r: r['merge'].update(merged=False),
            'Merged tree differs': lambda r: r['commit'].update(tree={'sha': 'other'}),
            'Merged tree differs from the tested': lambda r: r['commit'].update(parents=[{'sha': 'a' * 40}]),
        }
        for message, mutate in cases.items():
            with self.subTest(message=message):
                self.publish_fixture(state='open', mutate=mutate, raises=message)

    def test_moved_master_blocks_publication_of_a_merged_candidate(self):
        self.publish_fixture(mutate=lambda r: r['commit'].update(tree={'sha': 'other'}), raises='Merged tree differs')

    def propose_fixture(self, wrong_head=False, wrong_base=False, existing=False):
        sha = 'c' * 40
        pr = dict(number=7, head={'sha': 'd' * 40 if wrong_head else sha, 'repo': {'full_name': 'owner/repo'}}, base={'ref': 'other' if wrong_base else 'master', 'repo': {'full_name': 'owner/repo'}})
        responses = [{}, [pr]] if existing else [{}, [], pr]
        with patch.dict(os.environ, GITHUB_REPOSITORY='owner/repo', CANDIDATE_SHA=sha, BROWSER_VERSION='6.7.7', GITHUB_RUN_ID='123'), patch.object(update, 'draft'), patch.object(update, 'api', side_effect=responses) as api:
            update.propose()
            self.assertEqual(api.call_count, len(responses))
            self.assertEqual(api.call_args_list[0].args[1]['context'], 'waterfox/verified-update')
            self.assertFalse(any('/reviews' in call.args[0] or '/merge' in call.args[0] for call in api.call_args_list))
            self.assertFalse(any(call.kwargs.get('method') in ('PUT', 'PATCH') for call in api.call_args_list))

    def test_candidate_is_proposed_without_merge_or_review(self):
        self.propose_fixture()

    def test_existing_candidate_pr_is_reused(self):
        self.propose_fixture(existing=True)

    def test_replaced_pr_head_or_base_blocks_proposal(self):
        for case in (dict(wrong_head=True), dict(wrong_base=True)):
            with self.subTest(case=case), self.assertRaisesRegex(ValueError, 'exact verified candidate'):
                self.propose_fixture(**case)

    def test_failed_draft_validation_opens_no_pr(self):
        with patch.object(update, 'draft', side_effect=ValueError('verification failed')), patch.object(update, 'api') as api:
            with self.assertRaises(ValueError):
                update.propose()
            api.assert_not_called()

    def test_base_checks_are_asked_by_name_and_must_pass(self):
        good = {'check_runs': [{'conclusion': 'success', 'app': {'slug': 'github-actions'}}]}
        with patch.object(update, 'api', return_value=good) as api:
            update.require_base_checks('owner/repo', 'a' * 40)
            self.assertEqual([call.args[0].split('check_name=')[1] for call in api.call_args_list], ['Analyze%20%28go%29', 'Analyze%20%28actions%29', 'run%20/%20zizmor'])
        for bad in ({'check_runs': []}, {'check_runs': [{'conclusion': 'failure', 'app': {'slug': 'github-actions'}}]}, {'check_runs': [{'conclusion': 'success', 'app': {'slug': 'other'}}]}):
            with self.subTest(bad=bad), patch.object(update, 'api', return_value=bad), self.assertRaisesRegex(ValueError, 'base security check'):
                update.require_base_checks('owner/repo', 'a' * 40)

if __name__ == '__main__':
    unittest.main()

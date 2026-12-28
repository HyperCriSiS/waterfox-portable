# Changelog

## 1.0.4-7 (2026-12-28)

* Waterfox bootstrap: 6.7.11. Launcher code and privacy defaults are unchanged.

## 1.0.4-6 (2026-12-06)

* Waterfox bootstrap: 6.7.10.
* The launcher can update itself. On the first start it asks whether to enable this, and Cancel postpones the question to the next start; the answer is kept as `self_update` in `waterfox-portable.yml` and can be changed there (`true` or `false`). When enabled, the update notice offers to download and install the new launcher and shows the progress of the download, which can be canceled. The download uses up to three connections when the server serves parts of a file. Only a launcher with a valid signature for its release is installed, otherwise the release page is offered as before. The update notice has the same three answers: Yes, No to skip the version, Cancel to be asked again at the next start.
* Publish the launcher of a release as `waterfox-portable.exe`, so a manual update needs no renaming.
* Sign the launcher of every release (`waterfox-portable.exe.sig`) and check that signature again before publication.
* List launcher changes that wait under "Unreleased" in the changelog entry of the release that ships them.

## 1.0.3-5 (2026-11-23)

* Waterfox bootstrap: 6.7.9.
* Compare launcher updates with the version built into the executable instead of portapp.json, and always check this fork.
* Check for launcher updates at most once a day, never on starts with arguments, and open the release page in the portable browser.

## 1.0.2-4 (2026-11-18)

* Show a one-time notice with a link to the release page when a newer portable launcher is published. Releases that only update Waterfox do not trigger it, since Waterfox updates itself.
* Close addonStartup.json.lz4 after reading it. The open handle kept Waterfox from saving add-on state while the launcher ran, so add-ons showed as disabled after a restart.

## 1.0.1-4 (2026-11-07)

* Waterfox bootstrap: 6.7.8. Launcher code and privacy defaults are unchanged.

## 1.0.1-3 (2026-10-27)

* Waterfox bootstrap: 6.7.7.
* Automatically create and merge only verified Waterfox update PRs, then publish the exact tested release files; never approve reviews or bypass branch rules.
* Add daily stable Waterfox checks with signature/provenance verification, fresh/existing profile smoke tests and draft-only release candidates.
* Require a verified automation run, merged candidate PR and unchanged release assets for manual publication.
* Update the bundled bootstrap browser to Waterfox 6.7.6 while keeping launcher versioning independent.
* Embed the default shortcut with Go instead of generating it with go-bindata.
* Use the module-pinned goversioninfo 1.7.0 tool for Windows resources.
* Release mutex handles only after successful creation, ignore empty cleanup environment paths and check configuration file close errors.
* Preserve browser self-updates, privacy defaults and the portable profile layout.

## 1.0.1-2 (2026/10/24)

* Restrict manual release permissions to the release job.
* Increase Dependabot version update cooldowns to seven days.
* Restore CI builds by selecting an exact archived Ant version.
* Point release, download and build badges at this fork.
* Update launcher and GitHub Actions dependencies.
* Keep Waterfox self-updates enabled and the portable profile under data.
* Bundled bootstrap browser remains Waterfox 6.6.7; launcher versioning is independent.

## 6.6.7-32 (2026/01/05)

* Waterfox 6.6.7
* Portapps 3.17.0

## 6.5.7-31 (2025/05/17)

* Waterfox 6.5.7
* Portapps 3.16.0

## 6.5.1-30 (2024/11/12)

* Waterfox 6.5.1
* Portapps 3.15.0

## 6.0.7-29 (2023/12/24)

* Waterfox 6.0.7
* Portapps 3.9.0

## 4.1.2.1-28 (2022/06/05)

* Waterfox 4.1.2.1
* Portapps 3.5.0

## 3.2.6-27 (2021/09/19)

* Waterfox 3.2.6

## 2021.08.1-26 (2021/09/19)

* Waterfox Classic 2021.08.1
* Portapps 3.3.1

## 3.2.3-25 (2021/06/11)

* Waterfox 3.2.3

## 2021.02-24 (2021/06/11)

* Waterfox Classic 2021.06

## 3.2.0-23 (2021/04/04)

* Waterfox 3.2.0

## 2021.02-22 (2021/04/04)

* Waterfox Classic 2021.02
* Portapps 3.3.0
* Cleanup registry keys (#51)

## 3.0.2-21 (2021/01/28)

* Waterfox 3.0.2

## 2021.01.1-20 (2021/01/28)

* Waterfox Classic 2021.01.1
* Portapps 3.1.0

## 3.0.1-19 (2020/12/12)

* Waterfox 3.0.1
* Portapps 3.0.3

## 2020.08.1-18 (2020/09/14)

* Waterfox Classic 2020.08.1

## 2020.07.2-17 (2020/08/27)

* Waterfox Classic 2020.07.2
* Portapps 2.6.0

## 2020.07.1-16 (2020/08/07)

* Waterfox Classic 2020.07.1
* Portapps 2.5.0

## 2020.05-15 (2020/06/09)

* Add `cleanup` config (#23)

## 2020.05-14 (2020/05/29)

* Fix addons startup (portapps/phyrox-portable#3)
* Portapps 2.4.4

## 2020.05-13 (2020/05/22)

* Waterfox Classic 2020.05
* Portapps 2.3.0

## 2020.04-12 (2020/04/21)

* Waterfox Classic 2020.04
* Portapps 2.1.2

## 2020.03.1-11 (2020/03/29)

* Waterfox Classic 2020.03.1

## 2020.01-10 (2020/01/20)

* Waterfox Classic 2020.01
* Portapps 1.31.0

## 2019.12-9 (2019/12/09)

* Waterfox Classic 2019.12
* Portapps 1.30.1

## 56.2.14-8 (2019/09/13)

* Fix addons disabled on startup (Issue #1)
* Portapps 1.26.1

## 56.2.14-7 (2019/09/05)

* Waterfox 56.2.14
* Portapps 1.26.0

## 56.2.13-6 (2019/08/20)

* Waterfox 56.2.13
* Portapps 1.25.0

## 56.2.12-5 (2019/07/12)

* Waterfox 56.2.12

## 56.2.11-4 (2019/06/21)

* Waterfox 56.2.11

## 56.2.10-4 (2019/06/06)

* Extensions break on path change (Issue portapps/firefox-portable#2)

## 56.2.10-3 (2019/05/18)

* Waterfox 56.2.10
* Portapps 1.24.1

## 56.2.9-1 (2019/05/04)

* Initial version based on Waterfox 56.2.9

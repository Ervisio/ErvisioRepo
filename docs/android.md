# Android app

The ErvisioRepo app for Android 8 and later. It works with any ErvisioRepo server.

## Install

Open the APK on the phone and allow the installation from that source when Android asks.

## Sign in

1. Tap **Sign in to git.ervisio.app**. For another server, tap **Use another server**, enter its address and tap **Sign in with the browser**.
2. The browser opens on the sign-in page of the server. Check that the code is the one shown by the app, then authorize it. The page names the app "eg (ErvisioRepo CLI)": the two share the same sign-in.
3. Go back to the app.

The app never sees your password. The access lasts as long as the server allows (a year, unless the administrator changed it), then the app asks you to sign in again. To revoke it earlier, open **Settings › Personal access tokens** on the site and remove the token with the name of the phone. Signing out in the app removes the token from the phone only.

## What you find

- **Home**: your open ToDos and your projects, each with the state of its last run.
- **A project**: Code, ToDo, Pulls and Actions in the bar; Issues, Releases, Commits, Branches, Tags and Settings under More. Tap the project name to switch to another one.
- **Notifications**: tap one to open it. In **Profile** you can turn on notifications on the phone. The app asks the server about every 15 minutes, and Android may delay the check to save battery.

## Edit code

Open a text file on a branch and tap **Edit**; the **+** beside the branch, or in a folder, writes a new file. **Commit** asks for the message and for the branch: the current one, or a new one, and then the app opens the pull request form. The trash button deletes the file, with a commit of its own.

You need write permission. Text files up to 1 MB and 10,000 lines can be edited, not tags, commits, LFS files or symbolic links. Protected branches refuse the commit as they refuse a push.

What you have not committed stays on the phone as a draft, also when Android closes the app: find it in **Home** under Drafts, or open the file again and tap **Resume**. Signing out deletes the drafts. If someone changed the file in the meantime, the app does not overwrite it: it asks whether to load the latest version or replace it with yours.

## Updates

When it opens, the app looks at the public [releases of ErvisioRepo on GitHub](https://github.com/Ervisio/ErvisioRepo/releases), at most once an hour. If one carries an APK with a higher version, it says so: **Update** downloads it and Android asks you to confirm. The first time, Android also asks to allow installations from ErvisioRepo. **Later** hides the notice for a day; **Profile** has the same check at any time. The check sends neither your account nor your token.

Version 0.1.0 has no such check: install 0.2.0 by hand once.

Creating projects, collaborators, secrets, inputs of manual workflows and administration stay on the site.

## Build

You need JDK 17 or later and the Android SDK (platform 37.0, build tools 37.0.0).

```sh
cd android
./gradlew assembleRelease lint
```

The release APK is signed when these variables are set, and left unsigned otherwise:

| Variable | Value |
|---|---|
| `EREPO_ANDROID_KEYSTORE` | Path of the keystore |
| `EREPO_ANDROID_KEYSTORE_PASSWORD` | Its password |
| `EREPO_ANDROID_KEY_ALIAS` | Alias of the key |
| `EREPO_ANDROID_KEY_PASSWORD` | Password of the key |

Keep the keystore safe and out of the repository: Android only installs an update signed with the same key.

### Publish an update

Every release published on GitHub gets the APK by itself: the workflow `.github/workflows/release-android.yml` builds it, signs it, checks the key and attaches it as `ErvisioRepo-<version>.apk`. To give phones a new version, raise `versionCode` and `versionName` in `android/app/build.gradle.kts` before the tag. When they stay the same, the release carries the APK and nobody is asked to update.

The workflow needs these secrets, once, in **Settings › Secrets and variables › Actions** of the GitHub repository:

| Secret | Value |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | The keystore, from `base64 -w0 <keystore>` |
| `ANDROID_KEYSTORE_PASSWORD` | Its password |
| `ANDROID_KEY_ALIAS` | Alias of the key |
| `ANDROID_KEY_PASSWORD` | Password of the key |

To add the APK to a release that is already out, open **Actions › Release Android app › Run workflow** and write its tag. An APK can also be attached by hand with the same name. The app reads the version from the file name, because the tag is the version of the server; it skips drafts and pre-releases and reads only the 30 latest releases.

A fork sets its own address with `-PupdatesUrl=https://api.github.com/repos/<owner>/<name>/releases`; an empty value turns the check off.

After a change to `design/tokens.css`, `web/src/ui/Icon.tsx` or the web fonts, run `python3 android/tools/gen_design.py` (it needs `fonttools` and `brotli`).

A debug build can reach a development server without TLS: from the emulator use `http://10.0.2.2:3400`, with the same address as `public_url`.

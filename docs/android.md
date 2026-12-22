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

After a change to `design/tokens.css`, `web/src/ui/Icon.tsx` or the web fonts, run `python3 android/tools/gen_design.py` (it needs `fonttools` and `brotli`).

A debug build can reach a development server without TLS: from the emulator use `http://10.0.2.2:3400`, with the same address as `public_url`.

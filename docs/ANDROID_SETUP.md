# Android Local Development & Build Setup

This guide explains what to install locally (Linux / WSL) to compile the shared Go core (`.aar`), build the Android `.apk`, and test on a device or emulator before pushing to GitHub Actions.

## 1. Prerequisites to Install

### A. JDK 17
```bash
sudo apt-get update
sudo apt-get install -y openjdk-17-jdk unzip
```
Verify: `javac -version` should report `17.x`.

### B. Android SDK Command-Line Tools & NDK
```bash
mkdir -p "$HOME/Android/Sdk/cmdline-tools"
cd /tmp
curl -fSL -o cmdline-tools.zip \
  https://dl.google.com/android/repository/commandlinetools-linux-11076708_latest.zip
unzip -q cmdline-tools.zip -d "$HOME/Android/Sdk/cmdline-tools"
mv "$HOME/Android/Sdk/cmdline-tools/cmdline-tools" "$HOME/Android/Sdk/cmdline-tools/latest"
rm cmdline-tools.zip
```

Add these exports to your `~/.bashrc` (or `~/.zshrc`) and reload your shell:
```bash
export ANDROID_HOME="$HOME/Android/Sdk"
export ANDROID_NDK_HOME="$ANDROID_HOME/ndk/27.2.12479018"
export PATH="$ANDROID_HOME/cmdline-tools/latest/bin:$ANDROID_HOME/platform-tools:$PATH"
```

Accept licenses and install Platform 35, Build-Tools 35, Platform-Tools (`adb`), and NDK:
```bash
yes | sdkmanager --licenses
sdkmanager "platform-tools" "platforms;android-35" "build-tools;35.0.0" "ndk;27.2.12479018"
```

### C. `gomobile` & `gobind`
```bash
go install golang.org/x/mobile/cmd/gomobile@latest
go install golang.org/x/mobile/cmd/gobind@latest
gomobile init
```
Make sure `$(go env GOPATH)/bin` is in your `PATH`.

### D. Gradle 8.11+
Either install via SDKMAN (`sdk install gradle 8.11.1`) or download directly:
```bash
curl -fSL -o /tmp/gradle.zip https://services.gradle.org/distributions/gradle-8.11.1-bin.zip
sudo unzip -q /tmp/gradle.zip -d /opt
sudo ln -sf /opt/gradle-8.11.1/bin/gradle /usr/local/bin/gradle
rm /tmp/gradle.zip
```

*(Alternatively, opening the `android/` directory in **Android Studio** automatically installs the SDK, NDK, JDK 17, and Gradle for you.)*

---

## 2. Building & Testing Locally

1. **Build the Go core `.aar` and run Android unit tests:**
   ```bash
   make test-android
   ```
2. **Build a debug APK for sideloading:**
   ```bash
   make build-android-debug
   ```
   Output: `android/app/build/outputs/apk/debug/app-debug.apk`

3. **Install onto a connected Android device (USB debugging enabled) or emulator:**
   ```bash
   adb install -r android/app/build/outputs/apk/debug/app-debug.apk
   ```

---

## 3. Signing Release APKs (GitHub Releases)

To allow users to upgrade sideloaded APKs without uninstalling first, generate a release keystore once:
```bash
keytool -genkey -v -keystore my-own-vpn-release.keystore \
  -alias myownvpn -keyalg RSA -keysize 2048 -validity 10000
```

Then add these 4 repository secrets in GitHub Settings → Secrets and variables → Actions:
- `ANDROID_KEYSTORE_BASE64`: `base64 -w 0 my-own-vpn-release.keystore`
- `ANDROID_KEYSTORE_PASSWORD`: your keystore password
- `ANDROID_KEY_ALIAS`: `myownvpn`
- `ANDROID_KEY_PASSWORD`: your key password

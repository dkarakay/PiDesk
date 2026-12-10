#!/bin/sh
# Builds firetv/PiDesk.apk with the bare Android build tools (no Gradle):
#   ANDROID_TOOLS=~/android-sdk/tools  (build-tools 30.0.3 + android.jar of API 30)
set -e
cd "$(dirname "$0")"
T=${ANDROID_TOOLS:-$HOME/android-sdk/tools}
B=build
rm -rf $B && mkdir -p $B/gen $B/obj
$T/aapt2 compile --dir res -o $B/res.zip
$T/aapt2 link -I $T/android.jar --manifest AndroidManifest.xml --min-sdk-version 22 --target-sdk-version 30 \
  --java $B/gen -o $B/base.apk $B/res.zip
javac -source 8 -target 8 -nowarn -Xlint:-options -bootclasspath $T/android.jar -d $B/obj \
  $(find src $B/gen -name '*.java')
$T/d8 --release --lib $T/android.jar --min-api 22 --output $B $(find $B/obj -name '*.class')
(cd $B && zip -q base.apk classes.dex)
$T/zipalign -f 4 $B/base.apk $B/aligned.apk
# A local signing key (made once). Keep it: updates must be signed with the same key.
[ -f pidesk.keystore ] || keytool -genkeypair -keystore pidesk.keystore -storepass pidesk-tv -keypass pidesk-tv \
  -alias pidesk -keyalg RSA -keysize 2048 -validity 10000 -dname "CN=PiDesk" >/dev/null 2>&1
$T/apksigner sign --ks pidesk.keystore --ks-pass pass:pidesk-tv --out PiDesk.apk $B/aligned.apk
echo "Built firetv/PiDesk.apk ($(du -k PiDesk.apk | cut -f1) KB)"

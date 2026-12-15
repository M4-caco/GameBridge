#!/bin/bash
# Opens the in-app QR scanner from both buttons and records whether the app survives.
set -u
PKG=app.gamebridge.debug
tap_id() { # tap the center of the view with the given resource id
  adb shell uiautomator dump /sdcard/ui.xml >/dev/null && adb pull -q /sdcard/ui.xml "shots/ui-$1.xml" >/dev/null
  read -r x1 y1 x2 y2 < <(grep -o "resource-id=\"$PKG:id/$1\"[^>]*bounds=\"[^\"]*\"" "shots/ui-$1.xml" | grep -o 'bounds="[^"]*"' | grep -o '[0-9]\+' | tr '\n' ' ')
  echo "$1 em $x1,$y1 $x2,$y2" >> shots/app-vivo.txt
  adb shell input tap $(( (x1 + x2) / 2 )) $(( (y1 + y2) / 2 ))
}
state() { echo "--- $1: pid=$(adb shell pidof $PKG || echo FECHOU) $(adb shell dumpsys activity activities | grep -m1 topResumedActivity)" >> shots/app-vivo.txt; }
: > shots/app-vivo.txt
adb shell settings put system user_rotation 0
sleep 3
adb shell pm grant $PKG android.permission.CAMERA || true
adb logcat -c
tap_id scanQr;    sleep 6; adb exec-out screencap -p > shots/leitor-icone.png; state "ícone QR"
adb shell input keyevent KEYCODE_BACK; sleep 3
tap_id scanQrBig; sleep 6; adb exec-out screencap -p > shots/leitor-botao.png; state "botão grande"
adb logcat -d -b crash > shots/crash.txt
adb logcat -d | grep -iE "zxing|journeyapps|ActivityTaskManager: (START|Displayed)|AndroidRuntime: (FATAL|java)" | tail -60 > shots/log.txt
exit 0

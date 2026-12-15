#!/bin/bash
# Opens the in-app QR scanner in the emulator and records whether the app survives.
set -u
adb shell settings put system user_rotation 0
sleep 3
adb shell pm grant app.gamebridge.debug android.permission.CAMERA || true
adb logcat -c
adb shell uiautomator dump /sdcard/ui2.xml && adb pull /sdcard/ui2.xml shots/ui2.xml
read -r x1 y1 x2 y2 < <(grep -o 'resource-id="app.gamebridge.debug:id/scanQrBig"[^>]*bounds="[^"]*"' shots/ui2.xml | grep -o 'bounds="[^"]*"' | grep -o '[0-9]\+' | tr '\n' ' ')
echo "botão em $x1,$y1 $x2,$y2"
adb shell input tap $(( (x1 + x2) / 2 )) $(( (y1 + y2) / 2 ))
sleep 6
adb exec-out screencap -p > shots/leitor-qr.png
adb logcat -d -b crash > shots/crash.txt
adb logcat -d | grep -iE "zxing|journeyapps|CaptureActivity|ActivityTaskManager: (START|Displayed)|AndroidRuntime|camera|PcView" | tail -80 > shots/log.txt
adb shell pidof app.gamebridge.debug > shots/app-vivo.txt || echo "APP FECHOU" > shots/app-vivo.txt
adb shell dumpsys activity activities | grep -m3 -i 'topResumedActivity\|mResumedActivity' >> shots/app-vivo.txt || true
exit 0

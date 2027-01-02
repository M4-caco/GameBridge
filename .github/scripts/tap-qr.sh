#!/bin/bash
# Opens the in-app QR scanner from both buttons and records whether the app survives.
set -u
PKG=app.gamebridge.debug
tap_id() { # tap the center of the view with the given resource id
  timeout 30 adb shell uiautomator dump /sdcard/ui.xml >/dev/null && adb pull -q /sdcard/ui.xml "shots/ui-$1.xml" >/dev/null
  read -r x1 y1 x2 y2 < <(grep -o "resource-id=\"$PKG:id/$1\"[^>]*bounds=\"[^\"]*\"" "shots/ui-$1.xml" | grep -o 'bounds="[^"]*"' | grep -o '[0-9]\+' | tr '\n' ' ')
  echo "$1 em $x1,$y1 $x2,$y2" >> shots/app-vivo.txt
  adb shell input tap $(( (x1 + x2) / 2 )) $(( (y1 + y2) / 2 ))
}
state() { echo "--- $1: pid=$(adb shell pidof $PKG || echo FECHOU) $(adb shell dumpsys activity activities | grep -m1 topResumedActivity)" >> shots/app-vivo.txt; }
: > shots/app-vivo.txt
adb shell settings put secure immersive_mode_confirmations confirmed
adb shell settings put system user_rotation 0
sleep 3
adb shell pm grant $PKG android.permission.CAMERA || true
adb logcat -c
tap_id scanQr;    sleep 6; adb exec-out screencap -p > shots/leitor-icone.png; state "ícone QR"
adb shell input keyevent KEYCODE_BACK; sleep 3
tap_id scanQrBig; sleep 6; adb exec-out screencap -p > shots/leitor-botao.png; state "botão grande"
adb logcat -d -b crash > shots/crash.txt
adb logcat -d | grep -iE "zxing|journeyapps|ActivityTaskManager: (START|Displayed)|AndroidRuntime: (FATAL|java)" | tail -60 > shots/log.txt
# Game screen (demo data): landscape like a phone in the GameSir, then move right twice with the D-pad
adb shell input keyevent KEYCODE_BACK; sleep 2
adb shell am start -S -n $PKG/com.limelight.PcView --ez gb_demo true; sleep 7
adb exec-out screencap -p > shots/jogos-retrato.png
adb shell settings put system accelerometer_rotation 0
adb shell settings put system user_rotation 1
adb shell wm user-rotation lock 1 || true
sleep 4
adb exec-out screencap -p > shots/jogos-1.png
adb shell input keyevent KEYCODE_DPAD_RIGHT; sleep 1
adb shell input keyevent KEYCODE_DPAD_RIGHT; sleep 2
adb exec-out screencap -p > shots/jogos-2.png
state "tela de jogos"
# Y on the selected game: PRO2SIR options panel
adb shell input keyevent KEYCODE_BUTTON_Y; sleep 3
adb exec-out screencap -p > shots/opcoes.png
# right to "Fundo", A: the submenu must open and take the controller
adb shell input keyevent KEYCODE_DPAD_RIGHT; sleep 1
adb shell input keyevent KEYCODE_BUTTON_A; sleep 3
adb exec-out screencap -p > shots/opcoes-fundo.png
adb shell input keyevent KEYCODE_DPAD_RIGHT; sleep 1
adb exec-out screencap -p > shots/opcoes-fundo-2.png
adb shell input keyevent KEYCODE_BUTTON_B; sleep 2
adb exec-out screencap -p > shots/opcoes-volta.png
adb shell input keyevent KEYCODE_BUTTON_B; sleep 2
# Start screen in landscape, then the simple settings
adb shell am start -S -n $PKG/com.limelight.PcView; sleep 6
adb exec-out screencap -p > shots/inicio-novo.png
tap_id settingsButton; sleep 4
adb exec-out screencap -p > shots/config.png
state "configurações"
adb shell input keyevent KEYCODE_DPAD_DOWN; sleep 1
adb shell input keyevent KEYCODE_DPAD_RIGHT; sleep 1
adb exec-out screencap -p > shots/config-2.png
adb shell input keyevent KEYCODE_DPAD_UP; sleep 1
adb shell input keyevent KEYCODE_DPAD_LEFT; sleep 1
adb shell input keyevent KEYCODE_BUTTON_A; sleep 2
adb exec-out screencap -p > shots/config-imagem.png
adb shell input keyevent KEYCODE_BUTTON_B; sleep 2
adb exec-out screencap -p > shots/config-volta.png
state "configurações, depois de entrar e voltar"
# The controller tester, at rest and with pieces pressed (the emulator has no controller; root opens a screen that isn't exported)
adb root; adb wait-for-device; sleep 2
adb shell am start -S -n $PKG/com.limelight.GbPadsActivity; sleep 9; adb exec-out screencap -p > shots/testador.png
adb shell am start -S -n $PKG/com.limelight.GbPadsActivity --ez gb_demo true; sleep 9; adb exec-out screencap -p > shots/testador-apertado.png
state "testador de controles"
for m in lado desl; do adb shell am start -S -n $PKG/com.limelight.GbPadsActivity --ez gb_demo true --es gb_model $m; sleep 6; adb exec-out screencap -p > shots/testador-$m.png; done
# Made-up controllers (uinput), from the settings' first line to the tester: the picture each one gets, and B held leaves
pad() { # name vendor product shot
  ev() { echo "{\"id\":1,\"command\":\"inject\",\"events\":[$1,0,0,0]}"; }
  { echo "{\"id\":1,\"command\":\"register\",\"name\":\"$1\",\"vid\":$2,\"pid\":$3,\"bus\":\"usb\",\"configuration\":[{\"type\":100,\"data\":[1,3]},{\"type\":101,\"data\":[256,304,305,307,308,310,311,312,313,314,315,316,317,318,708]},{\"type\":103,\"data\":[0,1,2,5,9,10,16,17]}],\"abs_info\":[$(for c in 0 1 2 5; do echo -n "{\"code\":$c,\"info\":{\"value\":0,\"minimum\":-100,\"maximum\":100,\"fuzz\":0,\"flat\":0,\"resolution\":0}},"; done)$(for c in 9 10; do echo -n "{\"code\":$c,\"info\":{\"value\":0,\"minimum\":0,\"maximum\":100,\"fuzz\":0,\"flat\":0,\"resolution\":0}},"; done){\"code\":16,\"info\":{\"value\":0,\"minimum\":-1,\"maximum\":1,\"fuzz\":0,\"flat\":0,\"resolution\":0}},{\"code\":17,\"info\":{\"value\":0,\"minimum\":-1,\"maximum\":1,\"fuzz\":0,\"flat\":0,\"resolution\":0}}]}"
    sleep 9; ev "3,17,-1"; ev "3,17,0"; sleep 1; ev "1,304,1"; ev "1,304,0"; sleep 4 # up from "Imagem" and A: the tester opens
    ev "1,304,1,1,310,1,1,256,1,1,708,1,3,0,-60,3,1,-50,3,16,1"; sleep 6; ev "1,304,0,1,310,0,1,256,0,1,708,0,1,305,1"; sleep 3; ev "1,305,0"; sleep 1; } | adb shell uinput - >> shots/uinput.txt 2>&1 &
  adb shell am start -S -n $PKG/com.limelight.GbSettingsActivity; sleep 4
  adb exec-out screencap -p > "shots/config-$4.png"
  sleep 12; adb exec-out screencap -p > "shots/controle-$4.png"; state "$4: aberto pelo controle"; sleep 9; state "$4: depois de segurar B"
  wait
}
pad "GameSir-X2 Pro" 13623 4176 gamesir
pad "DualSense Wireless Controller" 1356 3302 dualsense
pad "Xbox Wireless Controller" 1118 2835 xbox
adb logcat -d -b crash > shots/crash.txt
exit 0

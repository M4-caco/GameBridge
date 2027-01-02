package com.limelight;

import android.app.Activity;
import android.graphics.Typeface;
import android.hardware.input.InputManager;
import android.os.Build;
import android.os.Bundle;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.InputDevice;
import android.view.KeyEvent;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.limelight.utils.UiHelper;

import java.util.Locale;

/**
 * The controller tester: what Android receives from each button, stick and trigger, before the app's own mapping. While a
 * controller is connected no button does anything else, and the only way out is holding B for a second; with none, a touch leaves.
 */
public class GbPadsActivity extends Activity implements InputManager.InputDeviceListener {
    private static final int HOLD_MS = 1000;
    private GbPadView pad;
    private TextView name, id, keys, hint;
    private View bar;
    private InputDevice shown; // the one in use: the last that sent something, or the first found
    private final Runnable leave = this::finish;

    /** A real gamepad for this screen. ControllerHandler's test also accepts any non-alphabetic keyboard (touchscreen, phone buttons). */
    private static boolean isPad(InputDevice d) {
        if (d == null || d.isVirtual()) return false;
        int s = d.getSources();
        return (s & InputDevice.SOURCE_GAMEPAD) == InputDevice.SOURCE_GAMEPAD || (s & InputDevice.SOURCE_JOYSTICK) == InputDevice.SOURCE_JOYSTICK;
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        UiHelper.gbImmersive(this);
        LinearLayout all = new LinearLayout(this);
        all.setOrientation(LinearLayout.VERTICAL);
        all.setBackgroundResource(R.drawable.gb_home_bg);
        all.setPadding(px(28), px(12), px(28), px(10));
        all.setOnClickListener(v -> { if (shown == null) finish(); });
        all.setFocusable(false); // clickable things get the focus from a controller, and Android paints it over the whole screen
        all.addView(name = text(18, GbSheet.TEXT, Gravity.CENTER));
        name.setTypeface(Typeface.DEFAULT_BOLD);
        all.addView(id = text(13, GbSheet.DIM, Gravity.CENTER));

        pad = new GbPadView(this);
        LinearLayout.LayoutParams plp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1);
        plp.topMargin = plp.bottomMargin = px(6);
        all.addView(pad, plp);

        FrameLayout foot = new FrameLayout(this); // what is pressed on the left; the hint stays still in the middle
        foot.addView(keys = text(14, GbSheet.ORANGE, Gravity.START), new FrameLayout.LayoutParams(px(230), ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.START | Gravity.CENTER_VERTICAL));
        LinearLayout mid = new LinearLayout(this);
        mid.setOrientation(LinearLayout.VERTICAL);
        mid.setGravity(Gravity.CENTER_HORIZONTAL);
        mid.addView(hint = text(13, GbSheet.DIM, Gravity.CENTER));
        FrameLayout track = new FrameLayout(this);
        track.setBackgroundColor(GbSheet.LINE_STRONG);
        bar = new View(this);
        bar.setBackgroundColor(GbSheet.ORANGE);
        bar.setPivotX(0);
        bar.setScaleX(0);
        track.addView(bar);
        LinearLayout.LayoutParams tlp = new LinearLayout.LayoutParams(px(150), px(4));
        tlp.topMargin = px(4);
        mid.addView(track, tlp);
        foot.addView(mid, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER));
        all.addView(foot);
        setContentView(all);

        if (getIntent().getBooleanExtra("gb_demo", false)) { // for the emulator's picture: no controller there
            java.util.Collections.addAll(pad.down, KeyEvent.KEYCODE_BUTTON_A, KeyEvent.KEYCODE_BUTTON_R1, KeyEvent.KEYCODE_DPAD_RIGHT);
            pad.lt = .5f; pad.rt = 1; pad.lx = -.6f; pad.ly = -.5f; pad.rx = .7f; pad.ry = .3f;
            say();
        }
    }

    private static String brand(int vendor) { // as BRANDS in site/app.js
        switch (vendor) {
            case 0x054c: return "Sony · ";
            case 0x045e: return "Microsoft · ";
            case 0x3537: return "GameSir · ";
            case 0x2dc8: return "8BitDo · ";
            case 0x057e: return "Nintendo · ";
            case 0x046d: return "Logitech · ";
            case 0x1532: return "Razer · ";
            case 0x0b05: return "ASUS · ";
            default: return "";
        }
    }

    private void show(InputDevice d) {
        shown = d;
        if (d == null) {
            name.setText("Nenhum controle");
            id.setText("Ligue por USB ou Bluetooth e aperte um botão.");
            hint.setText("Toque na tela para voltar");
            return;
        }
        StringBuilder s = new StringBuilder(brand(d.getVendorId())).append(String.format(Locale.ROOT, "%04x:%04x", d.getVendorId(), d.getProductId()))
                .append(d.getMotionRange(MotionEvent.AXIS_LTRIGGER) != null || d.getMotionRange(MotionEvent.AXIS_BRAKE) != null ? " · gatilhos analógicos" : " · gatilhos como botão");
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            android.hardware.BatteryState b = d.getBatteryState();
            if (b.isPresent() && !Float.isNaN(b.getCapacity())) s.append(String.format(Locale.ROOT, " · bateria %.0f%%", b.getCapacity() * 100));
        }
        name.setText(d.getName());
        id.setText(s);
        hint.setText("Segure B por 1 segundo para sair");
    }

    private void find() {
        InputDevice first = null;
        for (int n : InputDevice.getDeviceIds()) {
            InputDevice d = InputDevice.getDevice(n);
            if (!isPad(d)) continue;
            if (shown != null && shown.getId() == n) return;
            if (first == null) first = d;
        }
        pad.down.clear(); // the one in use left with something pressed
        pad.lx = pad.ly = pad.rx = pad.ry = pad.lt = pad.rt = pad.hatX = pad.hatY = 0;
        hold(false);
        say();
        show(first);
    }

    private void say() { // every button by its name, also those the picture doesn't have
        StringBuilder s = new StringBuilder();
        for (int k : pad.down) s.append(s.length() > 0 ? "  " : "").append(KeyEvent.keyCodeToString(k).replace("KEYCODE_", "").replace("BUTTON_", "").replace("DPAD_UP", "↑").replace("DPAD_DOWN", "↓").replace("DPAD_LEFT", "←").replace("DPAD_RIGHT", "→").replace("THUMB", "analógico "));
        keys.setText(s);
        pad.changed();
    }

    private void hold(boolean on) {
        bar.removeCallbacks(leave);
        bar.animate().cancel();
        bar.setScaleX(0);
        if (!on) return;
        bar.animate().scaleX(1).setDuration(HOLD_MS).setInterpolator(null).start();
        bar.postDelayed(leave, HOLD_MS);
    }

    @Override
    public boolean dispatchKeyEvent(KeyEvent e) {
        InputDevice dev = e.getDevice(); // looked up once: it can disconnect between calls
        if (!isPad(dev)) return super.dispatchKeyEvent(e); // the phone's own keys
        if (shown == null || shown.getId() != dev.getId()) show(dev);
        int k = e.getKeyCode();
        boolean b = k == KeyEvent.KEYCODE_BUTTON_B || k == KeyEvent.KEYCODE_BACK; // some controllers send B as Back
        if (e.getAction() == KeyEvent.ACTION_DOWN && e.getRepeatCount() == 0) {
            pad.down.add(k);
            if (b) hold(true);
        } else if (e.getAction() == KeyEvent.ACTION_UP) {
            pad.down.remove(k);
            if (b) hold(false);
        }
        say();
        return true;
    }

    @Override
    public boolean dispatchGenericMotionEvent(MotionEvent e) {
        if ((e.getSource() & InputDevice.SOURCE_JOYSTICK) != InputDevice.SOURCE_JOYSTICK) return super.dispatchGenericMotionEvent(e);
        pad.lx = e.getAxisValue(MotionEvent.AXIS_X);
        pad.ly = e.getAxisValue(MotionEvent.AXIS_Y);
        pad.rx = e.getAxisValue(MotionEvent.AXIS_Z) != 0 ? e.getAxisValue(MotionEvent.AXIS_Z) : e.getAxisValue(MotionEvent.AXIS_RX);
        pad.ry = e.getAxisValue(MotionEvent.AXIS_RZ) != 0 ? e.getAxisValue(MotionEvent.AXIS_RZ) : e.getAxisValue(MotionEvent.AXIS_RY);
        pad.lt = Math.max(e.getAxisValue(MotionEvent.AXIS_LTRIGGER), e.getAxisValue(MotionEvent.AXIS_BRAKE));
        pad.rt = Math.max(e.getAxisValue(MotionEvent.AXIS_RTRIGGER), e.getAxisValue(MotionEvent.AXIS_GAS));
        pad.hatX = e.getAxisValue(MotionEvent.AXIS_HAT_X);
        pad.hatY = e.getAxisValue(MotionEvent.AXIS_HAT_Y);
        pad.changed();
        return true;
    }

    @Override
    public void onBackPressed() { // the phone's Back
        if (shown == null) super.onBackPressed();
    }

    @Override public void onInputDeviceAdded(int n) { find(); }
    @Override public void onInputDeviceRemoved(int n) { find(); }
    @Override public void onInputDeviceChanged(int n) { }

    @Override
    protected void onResume() {
        super.onResume();
        ((InputManager) getSystemService(INPUT_SERVICE)).registerInputDeviceListener(this, null);
        if (!getIntent().getBooleanExtra("gb_demo", false)) find();
        else show(null);
    }

    @Override
    protected void onPause() {
        super.onPause();
        hold(false);
        ((InputManager) getSystemService(INPUT_SERVICE)).unregisterInputDeviceListener(this);
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) UiHelper.gbImmersive(this);
    }

    private TextView text(int sp, int color, int gravity) {
        TextView t = new TextView(this);
        t.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        t.setTextColor(color);
        t.setGravity(gravity);
        t.setMaxLines(1);
        t.setEllipsize(android.text.TextUtils.TruncateAt.END);
        return t;
    }

    private int px(float v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }
}

package com.limelight;

import android.app.Activity;
import android.graphics.drawable.GradientDrawable;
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
 * Connected controllers and a live tester: what Android receives from each button, stick and trigger, before the
 * app's own mapping. Every button is tested here, B included, so leaving is: hold B, or touch the top-right label ("Toque aqui para voltar" while no controller is found).
 */
public class GbPadsActivity extends Activity {
    private GbPadView pad;
    private TextView list, last, back, hint, openBt;
    private long bDownAt;
    private static final String WRONG_MODE = "Controle no modo errado? Troque para o modo Android ou Xbox e pareie de novo.\n\n"
            + "No BSP-D3:\n1. No Bluetooth do celular, esqueça o \"D3\".\n2. Desligue o controle: segure HOME 3 s.\n"
            + "3. Com RB apertado, aperte HOME.\n4. Pareie \"Xbox Wireless Controller\".";
    private final android.hardware.input.InputManager.InputDeviceListener devs = new android.hardware.input.InputManager.InputDeviceListener() {
        @Override public void onInputDeviceAdded(int id) { listDevices(); }
        @Override public void onInputDeviceRemoved(int id) { listDevices(); }
        @Override public void onInputDeviceChanged(int id) { listDevices(); }
    };

    /** A real gamepad for this screen. ControllerHandler's test also accepts any non-alphabetic keyboard (touchscreen, phone buttons). */
    private static boolean isPad(InputDevice d) {
        int s = d.getSources();
        return (s & InputDevice.SOURCE_GAMEPAD) == InputDevice.SOURCE_GAMEPAD || (s & InputDevice.SOURCE_JOYSTICK) == InputDevice.SOURCE_JOYSTICK;
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        UiHelper.gbImmersive(this);
        float dp = getResources().getDisplayMetrics().density;
        FrameLayout root = new FrameLayout(this);
        root.setBackgroundResource(R.drawable.gb_home_bg);
        LinearLayout all = new LinearLayout(this);
        all.setOrientation(LinearLayout.VERTICAL);
        all.setPadding(px(36), px(22), px(36), px(18));
        root.addView(all);

        LinearLayout top = new LinearLayout(this);
        top.setGravity(Gravity.CENTER_VERTICAL);
        android.text.SpannableString brand = new android.text.SpannableString("PRO2SIR"); // same top bar as Configurações
        brand.setSpan(new android.text.style.ForegroundColorSpan(GbSheet.ORANGE), 3, 4, 0);
        TextView b = text("", 18, false, GbSheet.TEXT);
        b.setText(brand);
        b.setTypeface(androidx.core.content.res.ResourcesCompat.getFont(this, R.font.audiowide));
        top.addView(b);
        top.addView(text("   Controles conectados", 18, true, GbSheet.DIM));
        top.addView(new View(this), new LinearLayout.LayoutParams(0, 1, 1));
        back = text("Segure B (1 s)  Voltar", 12, true, GbSheet.DIM);
        back.setPadding(px(12), px(8), px(4), px(8));
        back.setOnClickListener(v -> finish());
        back.setFocusable(true); // reachable when the controller only sends keyboard arrows
        back.setOnFocusChangeListener(this::showFocus);
        top.addView(back);
        all.addView(top);

        LinearLayout body = new LinearLayout(this);
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1);
        blp.topMargin = px(14);
        all.addView(body, blp);

        LinearLayout side = new LinearLayout(this);
        side.setOrientation(LinearLayout.VERTICAL);
        side.setPadding(px(18), px(14), px(18), px(14));
        side.setBackground(glass(px(20)));
        LinearLayout info = new LinearLayout(this);
        info.setOrientation(LinearLayout.VERTICAL);
        list = text("", 13, false, GbSheet.TEXT);
        info.addView(list);
        hint = text(WRONG_MODE, 12, false, GbSheet.DIM);
        hint.setPadding(0, px(10), 0, 0);
        info.addView(hint);
        openBt = text("Abrir o Bluetooth do celular", 13, true, GbSheet.ORANGE);
        openBt.setPadding(0, px(10), 0, px(4));
        openBt.setFocusable(true);
        openBt.setOnFocusChangeListener(this::showFocus);
        openBt.setOnClickListener(v -> {
            try { startActivity(new android.content.Intent(android.provider.Settings.ACTION_BLUETOOTH_SETTINGS)); } catch (RuntimeException ignored) { }
        });
        info.addView(openBt);
        android.widget.ScrollView scroll = new android.widget.ScrollView(this); // small phones: the hint scrolls, the status line stays
        scroll.addView(info);
        side.addView(scroll, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1));
        last = text("Aperte qualquer botão do controle.", 13, true, GbSheet.ORANGE);
        last.setPadding(0, px(14), 0, 0);
        side.addView(last);
        body.addView(side, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.MATCH_PARENT, 2));

        pad = new GbPadView(this);
        LinearLayout.LayoutParams plp = new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.MATCH_PARENT, 5);
        plp.leftMargin = px(12);
        if (getIntent().getBooleanExtra("gb_demo", false)) { // for the emulator's picture: no controller there
            java.util.Collections.addAll(pad.down, KeyEvent.KEYCODE_BUTTON_A, KeyEvent.KEYCODE_BUTTON_R1, KeyEvent.KEYCODE_DPAD_RIGHT);
            pad.lt = .5f; pad.rt = 1; pad.lx = -.6f; pad.ly = -.5f; pad.rx = .7f; pad.ry = .3f;
        }
        body.addView(pad, plp);

        setContentView(root);
    }

    private void listDevices() {
        StringBuilder sb = new StringBuilder(), other = new StringBuilder();
        java.util.Set<String> pads = new java.util.HashSet<>();
        for (int id : InputDevice.getDeviceIds()) {
            InputDevice d = InputDevice.getDevice(id);
            if (d != null && !d.isVirtual() && isPad(d)) pads.add(d.getDescriptor());
        }
        for (int id : InputDevice.getDeviceIds()) {
            InputDevice d = InputDevice.getDevice(id);
            if (d == null || d.isVirtual()) continue;
            if (!isPad(d)) {
                // A controller in the wrong mode shows up as a keyboard or mouse; a working pad's own extra key node shares its descriptor.
                // shortcut: isExternal needs Android 10, older phones only get the hint
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && d.isExternal() && !pads.contains(d.getDescriptor())
                        && (d.getKeyboardType() == InputDevice.KEYBOARD_TYPE_ALPHABETIC || d.supportsSource(InputDevice.SOURCE_MOUSE))) {
                    other.append("\n").append(d.getName());
                }
                continue;
            }
            if (sb.length() > 0) sb.append("\n\n");
            sb.append(d.getName());
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.KITKAT) {
                sb.append(String.format(Locale.ROOT, "\nID %04x:%04x", d.getVendorId(), d.getProductId()));
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.KITKAT && d.getControllerNumber() > 0) sb.append(" · jogador ").append(d.getControllerNumber());
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                android.hardware.BatteryState b = d.getBatteryState();
                if (b.isPresent() && !Float.isNaN(b.getCapacity())) sb.append(String.format(Locale.ROOT, " · bateria %.0f%%", b.getCapacity() * 100));
            }
            sb.append(d.getVibrator().hasVibrator() ? "\nVibra" : "\nSem vibração").append(d.getMotionRange(MotionEvent.AXIS_LTRIGGER) != null
                    || d.getMotionRange(MotionEvent.AXIS_BRAKE) != null ? " · gatilhos analógicos" : " · gatilhos como botão");
        }
        boolean none = pads.isEmpty();
        if (none) sb.append("Nenhum controle encontrado. Conecte por USB ou Bluetooth e aperte um botão.");
        if (none && other.length() > 0) sb.append("\n\nAparece como teclado ou mouse, não como controle:").append(other);
        list.setText(sb);
        hint.setVisibility(none ? View.VISIBLE : View.GONE);
        openBt.setVisibility(none ? View.VISIBLE : View.GONE);
        back.setText(none ? "Toque aqui para voltar" : "Segure B (1 s)  Voltar"); // holding B only works once a real controller is there
    }

    @Override
    public boolean dispatchKeyEvent(KeyEvent e) {
        InputDevice dev = e.getDevice(); // looked up once: it can disconnect between calls
        if (dev == null || !isPad(dev)) { // phone's own keys, or a controller in keyboard mode
            if (dev != null && hint.getVisibility() == View.VISIBLE && Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && dev.isExternal()
                    && e.getAction() == KeyEvent.ACTION_DOWN && e.getRepeatCount() == 0) {
                last.setText(dev.getName() + " parece estar no modo teclado. Veja os passos acima.");
                last.setTextColor(GbSheet.DIM);
            }
            return super.dispatchKeyEvent(e);
        }
        int k = e.getKeyCode();
        boolean b = k == KeyEvent.KEYCODE_BUTTON_B || k == KeyEvent.KEYCODE_BACK; // some controllers send B as Back
        if (e.getAction() == KeyEvent.ACTION_DOWN) {
            if (e.getRepeatCount() == 0) {
                pad.down.add(k);
                if (b) bDownAt = e.getEventTime();
                last.setTextColor(GbSheet.ORANGE);
                last.setText("Último: " + KeyEvent.keyCodeToString(k).replace("KEYCODE_", "").replace("BUTTON_", "") + " · " + dev.getName());
            }
        } else if (e.getAction() == KeyEvent.ACTION_UP) {
            pad.down.remove(k);
            if (b && e.getEventTime() - bDownAt > 1200) finish();
        }
        pad.changed();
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
    protected void onResume() {
        super.onResume();
        ((android.hardware.input.InputManager) getSystemService(INPUT_SERVICE)).registerInputDeviceListener(devs, null);
        listDevices(); // back from the phone's Bluetooth settings
    }

    @Override
    protected void onPause() {
        super.onPause();
        ((android.hardware.input.InputManager) getSystemService(INPUT_SERVICE)).unregisterInputDeviceListener(devs);
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) UiHelper.gbImmersive(this);
    }

    private TextView text(String s, int sp, boolean bold, int color) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        t.setTextColor(color);
        if (bold) t.setTypeface(t.getTypeface(), android.graphics.Typeface.BOLD);
        return t;
    }

    private void showFocus(View v, boolean has) {
        v.setBackground(has ? glass(px(8)) : null);
    }

    private GradientDrawable glass(int radius) {
        GradientDrawable g = new GradientDrawable();
        g.setColor(GbSheet.SHEET);
        g.setCornerRadius(radius);
        g.setStroke(Math.max(1, px(1)), GbSheet.LINE);
        return g;
    }

    private int px(float v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }
}

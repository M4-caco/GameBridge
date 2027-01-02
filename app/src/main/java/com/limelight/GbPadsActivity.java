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
    private TextView name, id, swap, extra, hint;
    private LinearLayout keys;
    private View bar;
    private InputDevice shown; // the one in use: the last that sent something, or the first found
    private final Runnable leave = this::finish;

    /** A real gamepad for this screen. ControllerHandler's test also accepts any non-alphabetic keyboard (touchscreen, phone buttons). */
    private static boolean isPad(InputDevice d) {
        if (d == null || d.isVirtual()) return false;
        int s = d.getSources();
        return (s & InputDevice.SOURCE_GAMEPAD) == InputDevice.SOURCE_GAMEPAD || (s & InputDevice.SOURCE_JOYSTICK) == InputDevice.SOURCE_JOYSTICK;
    }

    /** The first controller connected (null: none). */
    static InputDevice first() {
        for (int n : InputDevice.getDeviceIds()) {
            InputDevice d = InputDevice.getDevice(n);
            if (isPad(d)) return d;
        }
        return null;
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
        FrameLayout head = new FrameLayout(this);
        LinearLayout who = new LinearLayout(this);
        who.setOrientation(LinearLayout.VERTICAL);
        who.addView(name = text(18, GbSheet.TEXT, Gravity.CENTER));
        name.setTypeface(Typeface.DEFAULT_BOLD);
        who.addView(id = text(13, GbSheet.DIM, Gravity.CENTER));
        FrameLayout.LayoutParams wlp = new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER_VERTICAL);
        wlp.leftMargin = wlp.rightMargin = px(130);
        head.addView(who, wlp);
        head.addView(swap = text(13, GbSheet.DIM, Gravity.CENTER_VERTICAL | Gravity.END), new FrameLayout.LayoutParams(px(126), px(48), Gravity.END));
        swap.setText("Trocar desenho");
        swap.setOnClickListener(v -> { // by touch only: a controller's buttons do nothing here
            prefs().edit().putString(modelKey(shown), GbPadView.MODELS.get((GbPadView.MODELS.indexOf(model(shown)) + 1) % GbPadView.MODELS.size())).apply();
            show(shown);
        });
        swap.setFocusable(false);
        all.addView(head);

        pad = new GbPadView(this);
        LinearLayout.LayoutParams plp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1);
        plp.topMargin = plp.bottomMargin = px(6);
        all.addView(pad, plp);

        FrameLayout foot = new FrameLayout(this); // what is pressed on the left; the hint stays still in the middle
        android.util.DisplayMetrics m = getResources().getDisplayMetrics();
        int side = Math.min(px(260), (Math.max(m.widthPixels, m.heightPixels) - px(56 + 230)) / 2); // what the middle leaves on a small phone
        foot.addView(keys = new LinearLayout(this), new FrameLayout.LayoutParams(side, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.START | Gravity.CENTER_VERTICAL));
        LinearLayout mid = new LinearLayout(this);
        mid.setOrientation(LinearLayout.VERTICAL);
        mid.setGravity(Gravity.CENTER_HORIZONTAL);
        mid.addView(hint = text(13, GbSheet.DIM, Gravity.CENTER), new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT)); // the default takes the bar's width and cuts it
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
        foot.addView(extra = text(11, GbSheet.DIM, Gravity.END), new FrameLayout.LayoutParams(side, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.END | Gravity.CENTER_VERTICAL));
        extra.setMaxLines(4);
        extra.setText("M1 e M2 vêm sem função. Segure View + Menu + M1 por 3 s e aperte o botão a imitar. O próprio M1 limpa.");
        all.addView(foot);
        setContentView(all);

        if (getIntent().getBooleanExtra("gb_demo", false)) { // for the emulator's picture: no controller there
            java.util.Collections.addAll(pad.down, KeyEvent.KEYCODE_BUTTON_A, KeyEvent.KEYCODE_BUTTON_R1, KeyEvent.KEYCODE_DPAD_RIGHT);
            pad.lt = .5f; pad.rt = 1; pad.lx = -.6f; pad.ly = -.5f; pad.rx = .7f; pad.ry = .3f;
            pad.down.add(-704);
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

    private android.content.SharedPreferences prefs() {
        return android.preference.PreferenceManager.getDefaultSharedPreferences(this);
    }

    private static String modelKey(InputDevice d) { // the picture the person chose for it
        return "gb_pad_model:" + (d.getVendorId() == 0 ? d.getName() : String.format(Locale.ROOT, "%04x:%04x", d.getVendorId(), d.getProductId()));
    }

    private String model(InputDevice d) {
        String own = prefs().getString(modelKey(d), null);
        return GbPadView.MODELS.contains(own) ? own : GbPadView.modelOf(d.getName(), d.getVendorId());
    }

    private void show(InputDevice d) {
        shown = d;
        String m = d != null ? model(d) : getIntent().getStringExtra("gb_model"); // that one for the emulator's picture
        pad.use(m == null ? "tele" : m);
        say();
        swap.setVisibility(d == null ? View.GONE : View.VISIBLE);
        boolean m1 = d != null && pad.isModel("tele") && GbPadView.gameSir(d.getName(), d.getVendorId()) && !d.getName().matches("(?i).*\\b(x[3-5]|g8).*");
        extra.setVisibility(m1 || d == null && getIntent().getBooleanExtra("gb_demo", false) ? View.VISIBLE : View.GONE);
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
        hint.setText("Segure " + pad.nameOf(KeyEvent.KEYCODE_BUTTON_B) + " por 1 segundo para sair");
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
        show(first);
    }

    private void say() { // every button by its name, also those the picture doesn't have
        keys.removeAllViews();
        for (int k : pad.down) {
            String n = k < 0 ? "Extra " + -k : pad.nameOf(k);
            if (n == null) n = KeyEvent.keyCodeToString(k).replace("KEYCODE_", "").replaceFirst("^BUTTON_(?=\\d)", "Extra ").replace("BUTTON_", "");
            TextView t = text(13, GbSheet.ON_ORANGE, Gravity.CENTER);
            t.setText(n);
            t.setPadding(px(9), px(2), px(9), px(2));
            android.graphics.drawable.GradientDrawable bg = new android.graphics.drawable.GradientDrawable();
            bg.setColor(GbSheet.ORANGE);
            bg.setCornerRadius(px(8));
            t.setBackground(bg);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            lp.rightMargin = px(6);
            keys.addView(t, lp);
        }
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
        if (!isPad(dev)) { // the phone's own keys; but some controllers send their extra buttons as a keyboard of the same vendor and product
            if (dev == null || shown == null || dev.getVendorId() == 0 || dev.getVendorId() != shown.getVendorId() || dev.getProductId() != shown.getProductId()) return super.dispatchKeyEvent(e);
        } else if (shown == null || shown.getId() != dev.getId()) show(dev);
        int k = e.getKeyCode() == KeyEvent.KEYCODE_UNKNOWN ? -e.getScanCode() : e.getKeyCode(); // one Android doesn't know: told apart by its scan code
        boolean b = k == KeyEvent.KEYCODE_BUTTON_B || k == KeyEvent.KEYCODE_BACK; // some controllers send B as Back
        if (e.getAction() == KeyEvent.ACTION_DOWN) { // not by the repeat count: Android counts a second unknown key as a repeat of the first
            if (pad.down.add(k) && b) hold(true);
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

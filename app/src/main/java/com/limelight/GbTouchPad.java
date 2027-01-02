package com.limelight;

import android.content.Context;
import android.content.SharedPreferences;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.graphics.Typeface;
import android.hardware.input.InputManager;
import android.os.Build;
import android.preference.PreferenceManager;
import android.view.HapticFeedbackConstants;
import android.view.DisplayCutout;
import android.view.InputDevice;
import android.view.MotionEvent;
import android.view.View;
import android.view.WindowInsets;

import com.limelight.binding.input.ControllerHandler;
import com.limelight.nvstream.input.ControllerPacket;
import com.limelight.preferences.PreferenceConfiguration;

/**
 * PRO2SIR on-screen controller (Controle v4): flat graphite pieces in one View, floating sticks, real multitouch.
 * Sends through ControllerHandler.reportOscState, the same path as Moonlight's on-screen controller (player 1).
 * Modes (gb_touchpad_mode): auto = shows without a physical controller and hides when one is connected, comes back on a
 * touch; always; off = only the PRO2SIR button, at the bottom in the middle (no physical controller), to open the game menu.
 */
final class GbTouchPad extends View implements SharedPreferences.OnSharedPreferenceChangeListener, InputManager.InputDeviceListener {
    static final String MODE = "gb_touchpad_mode", SIZE = "gb_touchpad_size", ALPHA = "gb_touchpad_alpha", GUIDE = "gb_touchpad_guide";
    private static final int AUTO = 0, ALWAYS = 1, OFF = 2;
    private static final int NONE = 0, PIECES = 1, STICK_L = 2, STICK_R = 3, MAX_ID = 16;
    private static final String[] LABEL = {"LT", "LB", "RT", "RB", "L", "R", "", "Y", "X", "B", "A"};
    private static final int TRIGGERS = (1 << GbPadLogic.LT) | (1 << GbPadLogic.RT);

    private final ControllerHandler handler;
    private final PreferenceConfiguration config;
    private final boolean watch;
    private final Runnable openMenu, keyboard;
    private final SharedPreferences prefs;
    private final InputManager input;
    private final GbPadLogic logic = new GbPadLogic();
    private final float dp;

    private int mode = AUTO, alpha = 60;
    private float size = 1, unit = 1;
    private boolean padAttached, padUsed; // a physical controller is connected / was just used (auto hides)

    // one slot per pointer id
    private final int[] kind = new int[MAX_ID], pieces = new int[MAX_ID];
    private final float[] px = new float[MAX_ID], py = new float[MAX_ID];
    private final float[] ty = new float[MAX_ID]; // where a finger that landed on LT/RT came down (it holds it); NaN: none
    private final int[] stickId = {-1, -1};
    private final float[] ox = new float[2], oy = new float[2], sx = new float[2], sy = new float[2];
    private final short[] sticks = new short[4];
    private int lastFlags, lastPressed, pressed, flags;
    private boolean drewStick;
    private long threeAt = -1; // 3 fingers came down at this time: a quick tap with them opens the keyboard, as on the game
    private short lastLx, lastLy, lastRx, lastRy;
    private byte lastLt, lastRt;

    private final Paint fill = new Paint(Paint.ANTI_ALIAS_FLAG), line = new Paint(Paint.ANTI_ALIAS_FLAG),
            text = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path[] tabs = new Path[4], arms = new Path[4], arrows = new Path[4];
    private final Path cross = new Path(), mark = new Path(), markScreen = new Path(), l3arrow = new Path(),
            viewIcon = new Path(), menuIcon = new Path(), guideIcon = new Path();
    private final RectF oval = new RectF();
    private final Typeface medium = Typeface.create("sans-serif-medium", Typeface.NORMAL);

    GbTouchPad(Context c, ControllerHandler handler, PreferenceConfiguration config, boolean watch, Runnable openMenu, Runnable keyboard) {
        super(c);
        this.handler = handler;
        this.config = config;
        this.watch = watch;
        this.openMenu = openMenu;
        this.keyboard = keyboard;
        dp = c.getResources().getDisplayMetrics().density;
        prefs = PreferenceManager.getDefaultSharedPreferences(c);
        input = (InputManager) c.getSystemService(Context.INPUT_SERVICE);
        line.setStyle(Paint.Style.STROKE);
        line.setStrokeCap(Paint.Cap.ROUND);
        line.setStrokeJoin(Paint.Join.ROUND);
        text.setTextAlign(Paint.Align.CENTER);
        for (int i = 0; i < 4; i++) {
            tabs[i] = new Path();
            arms[i] = new Path();
            arrows[i] = new Path();
        }
        buildIcons();
        for (int i = 0; i < MAX_ID; i++) kind[i] = NONE;
        java.util.Arrays.fill(ty, Float.NaN);
        readPrefs();
        padAttached = anyPad();
        padUsed = padAttached; // auto: starts hidden when a controller is already connected
        publish();
    }

    // ---- state ----

    private boolean full() {
        return !watch && (mode == ALWAYS || (mode == AUTO && !padUsed));
    }

    private boolean smallHome() {
        return !full() && !padAttached && (watch || mode == OFF);
    }

    private void publish() {
        config.gbTouchpad = !watch && mode != OFF; // ControllerHandler: declare player 1, phone rumble
    }

    private void readPrefs() {
        String m = prefs.getString(MODE, "auto");
        mode = "always".equals(m) ? ALWAYS : "off".equals(m) ? OFF : AUTO;
        String s = prefs.getString(SIZE, "m");
        size = "s".equals(s) ? .85f : "l".equals(s) ? 1.15f : 1;
        int a;
        try {
            a = prefs.getInt(ALPHA, 60);
        } catch (ClassCastException e) { // stored as text by a list preference
            try {
                a = Integer.parseInt(prefs.getString(ALPHA, "60"));
            } catch (RuntimeException e2) {
                a = 60;
            }
        }
        alpha = Math.max(30, Math.min(80, a));
        logic.guide = prefs.getBoolean(GUIDE, false);
    }

    /** The whole controller is on the screen now (Game shows its tip instead of the keyboard's). */
    boolean shown() {
        return full();
    }

    @Override
    public void onSharedPreferenceChanged(SharedPreferences p, String key) {
        if (!MODE.equals(key) && !SIZE.equals(key) && !ALPHA.equals(key) && !GUIDE.equals(key)) return;
        readPrefs();
        if (MODE.equals(key)) padUsed = false; // just picked in the menu: show it now (auto hides again on a button)
        publish();
        releaseAll();
        relayout();
    }

    private static boolean isPad(InputDevice d) {
        if (d == null || d.isVirtual()) return false;
        int s = d.getSources();
        return (s & InputDevice.SOURCE_GAMEPAD) == InputDevice.SOURCE_GAMEPAD
                || (s & InputDevice.SOURCE_JOYSTICK) == InputDevice.SOURCE_JOYSTICK;
    }

    static boolean anyPad() {
        for (int id : InputDevice.getDeviceIds()) if (isPad(InputDevice.getDevice(id))) return true;
        return false;
    }

    /** A key from any device (Game calls this for every key down): a physical controller button hides it in auto. */
    void physicalKey(InputDevice d) {
        if (!isPad(d)) return;
        if (!padAttached) {
            padAttached = true;
            invalidate();
        }
        if (mode == AUTO && !padUsed) {
            padUsed = true;
            releaseAll();
            invalidate();
        }
    }

    /** A joystick motion from a physical controller: a stick or D-pad really moved (not just noise). */
    void physicalMotion(MotionEvent e) {
        if (mode != AUTO || padUsed || !isPad(e.getDevice())) return;
        if (Math.abs(e.getAxisValue(MotionEvent.AXIS_X)) > .5f || Math.abs(e.getAxisValue(MotionEvent.AXIS_Y)) > .5f
                || Math.abs(e.getAxisValue(MotionEvent.AXIS_Z)) > .5f || Math.abs(e.getAxisValue(MotionEvent.AXIS_RZ)) > .5f
                || e.getAxisValue(MotionEvent.AXIS_HAT_X) != 0 || e.getAxisValue(MotionEvent.AXIS_HAT_Y) != 0) {
            physicalKey(e.getDevice());
        }
    }

    @Override
    public void onInputDeviceAdded(int id) {
        if (isPad(InputDevice.getDevice(id))) {
            padAttached = padUsed = true; // auto hides at once, before any button
            releaseAll();
            invalidate();
        }
    }

    @Override
    public void onInputDeviceRemoved(int id) {
        padAttached = anyPad();
        if (!padAttached && padUsed) { // the controller left: the screen one comes back
            padUsed = false;
            invalidate();
        }
    }

    @Override
    public void onInputDeviceChanged(int id) {
    }

    @Override
    protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        prefs.registerOnSharedPreferenceChangeListener(this);
        input.registerInputDeviceListener(this, null);
    }

    @Override
    protected void onDetachedFromWindow() {
        prefs.unregisterOnSharedPreferenceChangeListener(this);
        input.unregisterInputDeviceListener(this);
        super.onDetachedFromWindow();
    }

    @Override
    public void onWindowFocusChanged(boolean focus) {
        super.onWindowFocusChanged(focus);
        if (!focus) releaseAll(); // the game menu (a dialog) took the screen: nothing stays held
    }

    @Override
    protected void onVisibilityChanged(View changed, int visibility) {
        super.onVisibilityChanged(changed, visibility);
        if (visibility != VISIBLE) releaseAll();
    }

    // ---- layout ----

    @Override
    protected void onSizeChanged(int w, int h, int ow, int oh) {
        relayout();
    }

    @Override
    public WindowInsets onApplyWindowInsets(WindowInsets in) {
        post(this::relayout);
        return super.onApplyWindowInsets(in);
    }

    private void relayout() {
        if (getWidth() == 0) return;
        unit = dp * GbPadLogic.scale(size, getHeight() / dp);
        float inL = 0, inR = 0;
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P && getRootWindowInsets() != null) {
            DisplayCutout cut = getRootWindowInsets().getDisplayCutout();
            if (cut != null) {
                inL = cut.getSafeInsetLeft() / unit;
                inR = cut.getSafeInsetRight() / unit;
            }
        }
        logic.layout(getWidth() / unit, getHeight() / unit, inL, inR);
        float[][] radii = {{26, 12, 12, 12}, {21, 12, 12, 21}, {12, 26, 12, 12}, {12, 21, 21, 12}}; // TL TR BR BL
        for (int p = 0; p < 4; p++) {
            float[] r = radii[p];
            tabs[p].reset();
            oval.set(logic.cx[p] - 58, logic.cy[p] - 21, logic.cx[p] + 58, logic.cy[p] + 21);
            tabs[p].addRoundRect(oval, new float[]{r[0], r[0], r[1], r[1], r[2], r[2], r[3], r[3]}, Path.Direction.CW);
        }
        float x = logic.cx[GbPadLogic.DPAD] - 66, y = logic.cy[GbPadLogic.DPAD] - 66;
        cross.reset();
        Path h = new Path();
        oval.set(x + 44, y, x + 88, y + 132);
        cross.addRoundRect(oval, 8, 8, Path.Direction.CW);
        oval.set(x, y + 44, x + 132, y + 88);
        h.addRoundRect(oval, 8, 8, Path.Direction.CW);
        cross.op(h, Path.Op.UNION);
        // arms lit when pressed: up, down, left, right (outer corners round)
        float[][] arm = {{44, 0, 88, 44}, {44, 88, 88, 132}, {0, 44, 44, 88}, {88, 44, 132, 88}};
        float[][] armR = {{8, 8, 0, 0}, {0, 0, 8, 8}, {8, 0, 0, 8}, {0, 8, 8, 0}};
        for (int i = 0; i < 4; i++) {
            arms[i].reset();
            oval.set(x + arm[i][0], y + arm[i][1], x + arm[i][2], y + arm[i][3]);
            float[] r = armR[i];
            arms[i].addRoundRect(oval, new float[]{r[0], r[0], r[1], r[1], r[2], r[2], r[3], r[3]}, Path.Direction.CW);
        }
        float cx = x + 66, cy = y + 66;
        tri(arrows[0], cx, y + 11, cx + 5, y + 17, cx - 5, y + 17);
        tri(arrows[1], cx, y + 121, cx + 5, y + 115, cx - 5, y + 115);
        tri(arrows[2], x + 11, cy, x + 17, cy - 5, x + 17, cy + 5);
        tri(arrows[3], x + 121, cy, x + 115, cy - 5, x + 115, cy + 5);
        invalidate();
    }

    private static void tri(Path p, float x1, float y1, float x2, float y2, float x3, float y3) {
        p.reset();
        p.moveTo(x1, y1);
        p.lineTo(x2, y2);
        p.lineTo(x3, y3);
        p.close();
    }

    /** Icons in their own grids: the PRO2SIR mark (viewBox 18 30 72 48), the L3/R3 arc (26), View and Menu (24). */
    private void buildIcons() {
        mark.setFillType(Path.FillType.EVEN_ODD);
        oval.set(22, 37, 40, 71);
        mark.addRoundRect(oval, new float[]{10, 10, 0, 0, 0, 0, 10, 10}, Path.Direction.CW);
        oval.set(68, 37, 86, 71);
        mark.addRoundRect(oval, new float[]{0, 0, 10, 10, 10, 10, 0, 0}, Path.Direction.CW);
        mark.addCircle(31, 46, 4.6f, Path.Direction.CW);
        mark.addCircle(77, 61, 4.6f, Path.Direction.CW);
        mark.addCircle(77, 42.26f, 2.1f, Path.Direction.CW);
        mark.addCircle(73.04f, 46, 2.1f, Path.Direction.CW);
        mark.addCircle(80.96f, 46, 2.1f, Path.Direction.CW);
        mark.addCircle(77, 49.74f, 2.1f, Path.Direction.CW);
        float a = 1.65f, b = 4.95f; // the D-pad hole: a plus sign around (31, 61)
        mark.moveTo(31 - a, 61 - b);
        mark.lineTo(31 + a, 61 - b);
        mark.lineTo(31 + a, 61 - a);
        mark.lineTo(31 + b, 61 - a);
        mark.lineTo(31 + b, 61 + a);
        mark.lineTo(31 + a, 61 + a);
        mark.lineTo(31 + a, 61 + b);
        mark.lineTo(31 - a, 61 + b);
        mark.lineTo(31 - a, 61 + a);
        mark.lineTo(31 - b, 61 + a);
        mark.lineTo(31 - b, 61 - a);
        mark.lineTo(31 - a, 61 - a);
        mark.close();
        markScreen.setFillType(Path.FillType.EVEN_ODD);
        markScreen.addRect(40, 38, 68, 70, Path.Direction.CW);
        markScreen.addRect(43, 41, 65, 67, Path.Direction.CW);
        tri(l3arrow, 10, 1.5f, 16, 1.5f, 13, 5.1f);
        viewIcon.addRect(4, 8, 15, 16, Path.Direction.CW);
        viewIcon.moveTo(9, 8);
        viewIcon.lineTo(9, 5);
        viewIcon.lineTo(20, 5);
        viewIcon.lineTo(20, 13);
        viewIcon.lineTo(15, 13);
        guideIcon.addCircle(12, 12, 9.6f, Path.Direction.CW); // the Link's Xbox button (viewBox 20), in this 24 grid
        guideIcon.moveTo(7.9f, 7.9f);
        guideIcon.lineTo(16.1f, 16.1f);
        guideIcon.moveTo(16.1f, 7.9f);
        guideIcon.lineTo(7.9f, 16.1f);
        for (int y = 7; y <= 17; y += 5) {
            menuIcon.moveTo(5, y);
            menuIcon.lineTo(19, y);
        }
    }

    // ---- touch ----

    @Override
    public boolean onTouchEvent(MotionEvent e) {
        int a = e.getActionMasked();
        if (a == MotionEvent.ACTION_CANCEL) {
            threeAt = -1;
            releaseAll();
            return true;
        }
        if (threeAt >= 0) { // the 3-finger gesture owns every finger until they all lift
            if (a == MotionEvent.ACTION_UP) {
                if (e.getEventTime() - threeAt < 300) keyboard.run(); // Game's THREE_FINGER_TAP_THRESHOLD
                threeAt = -1;
            }
            return true;
        }
        if (a == MotionEvent.ACTION_POINTER_DOWN && e.getPointerCount() == 3 && full()) {
            threeAt = e.getEventTime();
            releaseAll(); // what the first two fingers pressed is let go
            return true;
        }
        float minHalf = 24 * dp / unit;
        if (a == MotionEvent.ACTION_DOWN || a == MotionEvent.ACTION_POINTER_DOWN) {
            int i = e.getActionIndex(), id = e.getPointerId(i);
            float x = e.getX(i) / unit, y = e.getY(i) / unit;
            if (!full()) {
                if (smallHome()) {
                    if (Math.abs(x - homeX()) <= Math.max(34, minHalf) && Math.abs(y - homeY()) <= Math.max(24, minHalf)) {
                        menu();
                        return true;
                    }
                    return false; // the rest of the screen stays the PC's touch
                }
                if (watch || mode != AUTO) return false;
                padUsed = false; // auto, hidden by a controller: a touch brings it back
                invalidate();
            }
            if (id >= MAX_ID) return true;
            int m = logic.hit(x, y, minHalf);
            if ((m & (1 << GbPadLogic.HOME)) != 0) {
                menu();
                return true;
            }
            px[id] = x;
            py[id] = y;
            ty[id] = Float.NaN;
            if (m != 0) {
                kind[id] = PIECES;
                pieces[id] = m;
                if (m == 1 << GbPadLogic.LT || m == 1 << GbPadLogic.RT) ty[id] = y; // holds the finger: down presses more
            } else {
                int s = x < logic.w / 2 ? 0 : 1;
                if (stickId[s] < 0) {
                    stickId[s] = id;
                    kind[id] = STICK_L + s;
                    ox[s] = sx[s] = x;
                    oy[s] = sy[s] = y;
                } else {
                    kind[id] = NONE;
                }
            }
            update();
        } else if (a == MotionEvent.ACTION_MOVE) {
            for (int i = 0; i < e.getPointerCount(); i++) {
                int id = e.getPointerId(i);
                if (id >= MAX_ID) continue;
                float x = e.getX(i) / unit, y = e.getY(i) / unit;
                if (kind[id] == PIECES) { // buttons don't hold the finger: sliding from A to B (or to RB) works
                    if (Float.isNaN(ty[id])) pieces[id] = logic.hit(x, y, minHalf) & ~(1 << GbPadLogic.HOME);
                    px[id] = x;
                    py[id] = y;
                } else if (kind[id] == STICK_L || kind[id] == STICK_R) {
                    int s = kind[id] - STICK_L;
                    sx[s] = x;
                    sy[s] = y;
                }
            }
            update();
        } else if (a == MotionEvent.ACTION_UP || a == MotionEvent.ACTION_POINTER_UP) {
            int id = e.getPointerId(e.getActionIndex());
            if (id < MAX_ID) {
                if (kind[id] == STICK_L || kind[id] == STICK_R) stickId[kind[id] - STICK_L] = -1;
                kind[id] = NONE;
                pieces[id] = 0;
                ty[id] = Float.NaN;
            }
            update();
        }
        return true;
    }

    private void menu() {
        releaseAll();
        performHapticFeedback(HapticFeedbackConstants.KEYBOARD_TAP);
        openMenu.run();
    }

    private void releaseAll() {
        for (int i = 0; i < MAX_ID; i++) {
            kind[i] = NONE;
            pieces[i] = 0;
        }
        java.util.Arrays.fill(ty, Float.NaN);
        stickId[0] = stickId[1] = -1;
        update();
    }

    private void update() {
        int p = 0, f = 0;
        float lv = 0, rv = 0;
        for (int i = 0; i < MAX_ID; i++) {
            if (kind[i] != PIECES) continue;
            p |= pieces[i];
            f |= logic.buttons(pieces[i], px[i], py[i]);
            // slid onto a trigger from elsewhere: 70 %, as a touch; landed on it: the finger's travel sets it
            float v = GbPadLogic.trigger(Float.isNaN(ty[i]) ? 0 : py[i] - ty[i], 2 * logic.hh[GbPadLogic.LT]);
            if ((pieces[i] & (1 << GbPadLogic.LT)) != 0) lv = Math.max(lv, v);
            if ((pieces[i] & (1 << GbPadLogic.RT)) != 0) rv = Math.max(rv, v);
        }
        for (int s = 0; s < 2; s++) {
            if (stickId[s] >= 0) GbPadLogic.stick(sx[s] - ox[s], sy[s] - oy[s], GbPadLogic.STICK_RANGE, sticks, s * 2);
            else sticks[s * 2] = sticks[s * 2 + 1] = 0;
        }
        if ((f & ~lastFlags) != 0 || (p & ~lastPressed & TRIGGERS) != 0) {
            performHapticFeedback(HapticFeedbackConstants.KEYBOARD_TAP);
        }
        boolean anyStick = stickId[0] >= 0 || stickId[1] >= 0;
        if (p != pressed || f != flags || anyStick || drewStick) invalidate();
        drewStick = anyStick;
        pressed = p;
        flags = f;
        byte lt = (byte) Math.round(lv * 255), rt = (byte) Math.round(rv * 255);
        if (f != lastFlags || lt != lastLt || rt != lastRt || sticks[0] != lastLx || sticks[1] != lastLy
                || sticks[2] != lastRx || sticks[3] != lastRy) {
            handler.reportOscState(f, sticks[0], sticks[1], sticks[2], sticks[3], lt, rt);
            lastFlags = f;
            lastLt = lt;
            lastRt = rt;
            lastLx = sticks[0];
            lastLy = sticks[1];
            lastRx = sticks[2];
            lastRy = sticks[3];
        }
        lastPressed = p;
    }

    // ---- drawing (no allocation here) ----

    // the lone PRO2SIR button (Desligado, or watching): where it is in the whole controller, as on the Link
    private float homeX() {
        return logic.cx[GbPadLogic.HOME];
    }

    private float homeY() {
        return logic.cy[GbPadLogic.HOME];
    }

    private int idle() {
        return Math.round(alpha * 2.55f) << 24 | 0x181A1E;
    }

    private int white(float a) {
        return Math.round(Math.min(1, a * alpha / 60f) * 255) << 24 | 0xFFFFFF;
    }

    private void base(boolean on) {
        fill.setColor(on ? GbSheet.ORANGE : idle());
        line.setColor(white(.16f));
        line.setStrokeWidth(1);
    }

    private void label(Canvas c, String s, float x, float y, float sz, boolean on) {
        text.setTypeface(medium);
        text.setTextSize(sz);
        text.setColor(on ? 0xFF1A0D04 : white(.85f));
        c.drawText(s, x, y + sz * .36f, text);
    }

    @Override
    protected void onDraw(Canvas c) {
        if (getWidth() == 0) return;
        c.save();
        c.scale(unit, unit);
        if (full()) drawPad(c);
        else if (smallHome()) drawHome(c, homeX(), homeY(), false);
        for (int s = 0; s < 2; s++) if (stickId[s] >= 0 && full()) drawStick(c, s);
        c.restore();
    }

    private void drawPad(Canvas c) {
        for (int p = 0; p < 4; p++) { // LT LB RT RB
            boolean on = (pressed & (1 << p)) != 0;
            c.save();
            if (on) c.scale(.96f, .96f, logic.cx[p], logic.cy[p]);
            base(on);
            c.drawPath(tabs[p], fill);
            if (!on) c.drawPath(tabs[p], line);
            text.setLetterSpacing(.03f);
            label(c, LABEL[p], logic.cx[p], logic.cy[p], 17, on);
            text.setLetterSpacing(0);
            c.restore();
        }
        for (int p = GbPadLogic.L3; p <= GbPadLogic.R3; p++) drawStickButton(c, p, (pressed & (1 << p)) != 0);
        // D-pad: one piece, only the pressed arm lights
        base(false);
        c.drawPath(cross, fill);
        c.drawPath(cross, line);
        for (int i = 0; i < 4; i++) {
            boolean on = (flags & DIRS[i]) != 0;
            if (on) {
                fill.setColor(GbSheet.ORANGE);
                c.drawPath(arms[i], fill);
            }
            fill.setColor(on ? 0xFF1A0D04 : white(.85f));
            c.drawPath(arrows[i], fill);
        }
        for (int p = GbPadLogic.Y; p <= GbPadLogic.A; p++) {
            boolean on = (pressed & (1 << p)) != 0;
            float r = on ? 28 * .96f : 28;
            base(on);
            c.drawCircle(logic.cx[p], logic.cy[p], r, fill);
            if (!on) c.drawCircle(logic.cx[p], logic.cy[p], r, line);
            label(c, LABEL[p], logic.cx[p], logic.cy[p], 21, on);
        }
        drawIconButton(c, GbPadLogic.VIEW, viewIcon);
        drawIconButton(c, GbPadLogic.MENU, menuIcon);
        if (logic.guide) drawIconButton(c, GbPadLogic.GUIDE, guideIcon);
        drawHome(c, logic.cx[GbPadLogic.HOME], logic.cy[GbPadLogic.HOME], true);
    }

    private static final int[] DIRS = {ControllerPacket.UP_FLAG, ControllerPacket.DOWN_FLAG, ControllerPacket.LEFT_FLAG, ControllerPacket.RIGHT_FLAG};

    private void drawStickButton(Canvas c, int p, boolean on) {
        float x = logic.cx[p], y = logic.cy[p];
        base(on);
        c.drawCircle(x, y, on ? 22 * .96f : 22, fill);
        if (!on) c.drawCircle(x, y, 22, line);
        int ink = on ? 0xFF1A0D04 : white(.85f);
        c.save();
        c.translate(x - 16, y - 16);
        c.scale(32 / 26f, 32 / 26f);
        line.setColor(ink);
        line.setStrokeWidth(1.6f);
        oval.set(3, 3.37f, 23, 23.37f);
        c.drawArc(oval, -66.4f, 312.8f, false, line); // open at the top, like the "press the stick" glyph
        fill.setColor(ink);
        c.drawPath(l3arrow, fill);
        text.setTypeface(medium);
        text.setColor(ink);
        text.setTextSize(11);
        c.drawText(LABEL[p], 12, 18, text);
        text.setTextSize(6.5f);
        c.drawText("3", 17.6f, 12.4f, text);
        c.restore();
    }

    private void drawIconButton(Canvas c, int p, Path icon) {
        boolean on = (pressed & (1 << p)) != 0;
        float x = logic.cx[p], y = logic.cy[p];
        base(on);
        c.drawCircle(x, y, on ? 20 * .96f : 20, fill);
        if (!on) c.drawCircle(x, y, 20, line);
        c.save();
        c.translate(x - 10, y - 10);
        c.scale(20 / 24f, 20 / 24f);
        line.setColor(on ? 0xFF1A0D04 : white(.85f));
        line.setStrokeWidth(1.75f);
        c.drawPath(icon, line);
        c.restore();
    }

    private void drawHome(Canvas c, float x, float y, boolean inPad) {
        base(false);
        if (!inPad) fill.setColor(Math.round(alpha * 1.8f) << 24 | 0x181A1E); // discreet when it is alone
        oval.set(x - 30, y - 20, x + 30, y + 20);
        c.drawRoundRect(oval, 20, 20, fill);
        c.drawRoundRect(oval, 20, 20, line);
        float s = 34 / 72f;
        c.save();
        c.translate(x - 54 * s, y - 54 * s); // centre of the mark's viewBox (18 30 72 48) on (x, y)
        c.scale(s, s);
        fill.setColor(white(inPad ? .85f : .6f));
        c.drawPath(mark, fill);
        fill.setColor(white(inPad ? .47f : .33f));
        c.drawPath(markScreen, fill);
        c.restore();
    }

    private void drawStick(Canvas c, int s) {
        float x = ox[s], y = oy[s], dx = sx[s] - x, dy = sy[s] - y, d = (float) Math.hypot(dx, dy);
        float travel = d == 0 ? 0 : Math.min(d, GbPadLogic.STICK_RANGE) / GbPadLogic.STICK_RANGE * 30 / d;
        line.setColor(white(.14f));
        line.setStrokeWidth(1);
        c.drawCircle(x, y, 56, line);
        fill.setColor(0xC7282B31);
        c.drawCircle(x + dx * travel, y + dy * travel, 26, fill);
        line.setColor(white(.22f));
        c.drawCircle(x + dx * travel, y + dy * travel, 26, line);
    }
}

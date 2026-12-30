package com.limelight;

import android.app.Activity;
import android.app.Dialog;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.StateListDrawable;
import android.text.SpannableString;
import android.text.style.ForegroundColorSpan;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowManager;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import java.util.ArrayList;
import java.util.List;

/**
 * PRO2SIR menu: a centered glass card over the blurred screen with one tile per choice, as in the settings. Built for the controller: D-pad moves, A picks, B closes (touch works too).
 * Used for every menu in the app instead of Android's generic dialogs.
 */
public final class GbSheet {
    interface Toggle { void set(boolean on); }
    interface Pick { void pick(int index); }

    // PRO2SIR tokens for code without a Context: the same values as res/values/gb_colors.xml (GbColorsTest checks).
    static final int FLOOR = 0xFF0E0F11, FLOOR_2 = 0xFF121316, SHEET = 0xFF17181C, SHEET_2 = 0xFF1E2025,
            LINE = 0x14FFFFFF, LINE_STRONG = 0x24FFFFFF, GLASS = 0xB818191D, GLASS_SOLID = 0xF018191D, GLASS_EDGE = 0x1AFFFFFF,
            TEXT = 0xFFF4F4F5, DIM = 0xFFA1A1AA, FAINT = 0xFF71717A,
            ORANGE = 0xFFFF6A00, ORANGE_HI = 0xFFFF7A1A, ORANGE_DARK = 0xFFE05A00, ON_ORANGE = 0xFF120A04, ORANGE_SOFT = 0x24FF6A00,
            OK = 0xFF34D399, WARN = 0xFFFBBF24, DANGER = 0xFFF87171;

    private final Activity act;
    private final Dialog dialog;
    private final LinearLayout list;
    private final float dp;
    private final List<View> rows = new ArrayList<>(); // the tiles
    private final FrameLayout.LayoutParams plp;
    private int focusFirst; // row focused when the panel opens
    private final GbSheet parent; // menu this one was opened from (hidden meanwhile, back on B)
    private static GbSheet opening; // set by sub() while it builds the next menu
    private View lastSub; // row that opened the current submenu

    GbSheet(Activity a, String title, String subtitle) {
        act = a;
        parent = opening;
        opening = null;
        dp = a.getResources().getDisplayMetrics().density;
        dialog = new Dialog(a, android.R.style.Theme_Translucent_NoTitleBar_Fullscreen) {
            @Override
            public boolean dispatchGenericMotionEvent(android.view.MotionEvent e) {
                return motion(e) || super.dispatchGenericMotionEvent(e);
            }
        };
        dialog.requestWindowFeature(Window.FEATURE_NO_TITLE);

        FrameLayout root = new FrameLayout(a);
        root.setBackgroundColor(0x66000000);
        root.setOnClickListener(v -> dialog.cancel()); // tap outside closes

        LinearLayout panel = new LinearLayout(a);
        panel.setOrientation(LinearLayout.VERTICAL);
        panel.setClickable(true);
        // glass: translucent panel with a thin light edge over the blurred screen (blur on Android 12+, else nearly solid)
        GradientDrawable bg = new GradientDrawable();
        boolean blur = android.os.Build.VERSION.SDK_INT >= 31 && a.getSystemService(WindowManager.class).isCrossWindowBlurEnabled();
        bg.setColor(blur ? GLASS : GLASS_SOLID);
        bg.setCornerRadius(a.getResources().getDimension(R.dimen.gb_r_panel));
        bg.setStroke(Math.max(1, px(1)), GLASS_EDGE);
        panel.setBackground(bg);
        panel.setPadding(px(20), px(18), px(20), px(14));

        TextView brand = text("", 11, false, DIM);
        SpannableString b = new SpannableString("PRO2SIR");
        b.setSpan(new ForegroundColorSpan(ORANGE), 3, 4, 0);
        brand.setText(b);
        brand.setLetterSpacing(0.15f);
        brand.setTypeface(androidx.core.content.res.ResourcesCompat.getFont(a, R.font.audiowide));
        panel.addView(brand);
        TextView t = text(title == null ? "" : title, 20, true, TEXT);
        t.setPadding(0, px(3), 0, 0);
        t.setMaxLines(1);
        t.setEllipsize(android.text.TextUtils.TruncateAt.END);
        panel.addView(t);
        if (subtitle != null) {
            TextView s = text(subtitle, 13, false, DIM);
            s.setPadding(0, px(4), 0, 0);
            panel.addView(s);
        }

        list = new LinearLayout(a);
        list.setOrientation(LinearLayout.VERTICAL);
        list.setPadding(0, px(12), 0, 0);
        ScrollView sv = new ScrollView(a);
        sv.setVerticalScrollBarEnabled(false);
        sv.addView(list);
        // wrap the rows, but shrink and scroll when they don't fit on screen
        panel.addView(sv, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, 1));

        if (GbTouchPad.anyPad()) { // the controller's hints, only with one connected
            TextView hints = text("A  Escolher      B  Voltar", 11, true, DIM);
            hints.setPadding(px(4), px(8), 0, 0);
            panel.addView(hints);
        }

        plp = new FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER);
        plp.topMargin = plp.bottomMargin = px(14);
        root.addView(panel, plp);
        dialog.setContentView(root);
        dialog.setCancelable(true);
        if (parent != null) dialog.setOnCancelListener(d -> parent.back());
        dialog.setOnKeyListener((d, k, e) -> key(k, e));

        Window w = dialog.getWindow();
        if (w != null) {
            w.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            w.setLayout(WindowManager.LayoutParams.MATCH_PARENT, WindowManager.LayoutParams.MATCH_PARENT);
            w.setWindowAnimations(android.R.style.Animation_Translucent);
            if (android.os.Build.VERSION.SDK_INT >= 31) {
                w.addFlags(WindowManager.LayoutParams.FLAG_BLUR_BEHIND);
                w.getAttributes().setBlurBehindRadius(px(28));
            } else {
                root.setBackgroundColor(0xAA000000); // no blur: darker dim keeps the panel readable
            }
            if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.P) {
                w.getAttributes().layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
            }
            w.getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY | View.SYSTEM_UI_FLAG_FULLSCREEN
                    | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_LAYOUT_STABLE);
        }
        panel.setAlpha(0f);
        panel.setScaleX(0.94f);
        panel.setScaleY(0.94f);
        dialog.setOnShowListener(d -> {
            panel.animate().alpha(1f).scaleX(1f).scaleY(1f).setDuration(200).setInterpolator(new android.view.animation.DecelerateInterpolator()).start();
            // FromTouch: still lands when the phone is in touch mode, so the controller always sees where it is
            if (!rows.isEmpty()) rows.get(Math.min(focusFirst, rows.size() - 1)).requestFocusFromTouch();
        });
    }

    /** On mobile data, says what playing uses and asks first; on anything else goes straight on. */
    public static void beforePlaying(Activity a, Runnable play) {
        if (!com.limelight.utils.NetHelper.isMobileData(a)) {
            play.run();
            return;
        }
        com.limelight.preferences.PreferenceConfiguration c = com.limelight.preferences.PreferenceConfiguration.readPreferences(a);
        Game.gbApplyQuality(c, android.preference.PreferenceManager.getDefaultSharedPreferences(a).getString(Game.GB_QUALITY, "auto"), true); // as the game will
        double gb = c.bitrate * 3600 / 8e6; // kbps
        new GbSheet(a, "Você está nos dados móveis", String.format(java.util.Locale.forLanguageTag("pt-BR"),
                "Jogar gasta até %.1f GB por hora do seu plano. No Wi-Fi não gasta.", gb))
                .action("Voltar", null, null)
                .action("Jogar assim mesmo", null, play)
                .show();
    }

    /** Icon for the tile added last. */
    GbSheet icon(int drawable) {
        android.widget.ImageView i = (android.widget.ImageView) ((LinearLayout) rows.get(rows.size() - 1)).getChildAt(0);
        i.setImageResource(drawable);
        i.setVisibility(View.VISIBLE);
        return this;
    }

    /** A tile that runs something and closes the menu. */
    GbSheet action(String label, String value, Runnable run) {
        row(label, value, TEXT, v -> { close(); if (run != null) run.run(); });
        return this;
    }

    /** A tile that opens another menu or picker (this one stays open underneath). */
    GbSheet sub(String label, String value, Runnable open) {
        row(label, value, TEXT, v -> {
            lastSub = v;
            dialog.hide();
            opening = this;
            try {
                open.run();
            } finally {
                if (opening == this) { // nothing opened: come back
                    opening = null;
                    back();
                }
            }
        });
        return this;
    }

    /** A red tile for things that close or lose something. */
    GbSheet danger(String label, Runnable run) {
        row(label, null, DANGER, v -> { close(); run.run(); });
        return this;
    }

    /** An on/off tile; stays open so several can be changed in a row. */
    GbSheet toggle(String label, boolean on, Toggle t) {
        return toggle(label, on, "Ligado", "Desligado", t);
    }

    GbSheet toggle(String label, boolean on, String yes, String no, Toggle t) {
        final boolean[] state = {on};
        final TextView[] value = new TextView[1];
        final Runnable show = () -> {
            value[0].setText(state[0] ? yes : no);
            value[0].setTextColor(state[0] ? ORANGE : DIM);
        };
        LinearLayout r = row(label, "", TEXT, v -> {
            state[0] = !state[0];
            show.run();
            t.set(state[0]);
        });
        value[0] = (TextView) r.getChildAt(2);
        show.run();
        return this;
    }

    /** A line of text the caller keeps updating (e.g. download progress). */
    TextView status(String s) {
        TextView n = text(s, 15, true, TEXT);
        n.setPadding(px(12), px(6), px(12), px(10));
        list.addView(n);
        return n;
    }

    GbSheet note(String s) {
        TextView n = text(s, 12, false, DIM);
        n.setPadding(px(12), px(2), px(12), px(8));
        list.addView(n);
        return this;
    }

    /** Runs when this menu goes away for good (a pick, B or a tap outside), not while a submenu covers it. */
    GbSheet onClose(Runnable r) {
        dialog.setOnDismissListener(d -> r.run());
        return this;
    }

    void show() {
        if (act.isFinishing()) return;
        int n = rows.size(), screen = act.getResources().getDisplayMetrics().widthPixels;
        int cols = n <= 4 ? Math.max(1, n) : n <= 6 ? 3 : n <= 8 ? 4 : n <= 10 ? 5 : 6;
        cols = Math.max(1, Math.min(cols, (screen - px(80)) / px(100)));
        plp.width = Math.min(screen - px(28), px(40) + Math.max(px(320), cols * px(cols > 4 ? 122 : 148)));
        LinearLayout line = null;
        for (int i = 0; i < n; i++) {
            if (i % cols == 0) {
                line = new LinearLayout(act);
                list.addView(line);
            }
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.MATCH_PARENT, 1);
            lp.setMargins(px(4), px(4), px(4), px(4));
            line.addView(rows.get(i), lp);
        }
        for (int i = n; i % cols != 0; i++) line.addView(new View(act), new LinearLayout.LayoutParams(0, 1, 1)); // the last line's tiles keep their size
        dialog.show();
    }

    void dismiss() {
        dialog.dismiss();
    }

    // Shown again after a submenu closed: focus goes back to the row that opened it (hiding cleared it).
    private void back() {
        dialog.show();
        if (lastSub != null) lastSub.post(lastSub::requestFocusFromTouch);
    }

    // A choice was made: this menu and the ones it was opened from all go away.
    private void close() {
        dialog.dismiss();
        if (parent != null) parent.close();
    }

    // Controller keys handled here, not left to Android's fallbacks, so every menu level behaves the same:
    // A picks on release, B goes back, the D-pad always lands on a row.
    private int stickDir; // where the D-pad hat or left stick was last, to move once per push

    private void move(int dir) {
        View f = dialog.getCurrentFocus();
        if (rows.isEmpty()) return;
        if (f == null || !rows.contains(f)) {
            rows.get(0).requestFocusFromTouch();
            return;
        }
        View next = f.focusSearch(dir);
        if (next != null && rows.contains(next)) next.requestFocusFromTouch();
    }

    // Many controllers (the X2 Pro too) send the D-pad as a hat axis, not as keys: move between rows here.
    private boolean motion(android.view.MotionEvent e) {
        if ((e.getSource() & android.view.InputDevice.SOURCE_JOYSTICK) != android.view.InputDevice.SOURCE_JOYSTICK
                || e.getAction() != android.view.MotionEvent.ACTION_MOVE) return false;
        float x = e.getAxisValue(android.view.MotionEvent.AXIS_HAT_X), y = e.getAxisValue(android.view.MotionEvent.AXIS_HAT_Y);
        if (x == 0 && y == 0) {
            x = e.getAxisValue(android.view.MotionEvent.AXIS_X);
            y = e.getAxisValue(android.view.MotionEvent.AXIS_Y);
        }
        int dir = y > 0.6f ? View.FOCUS_DOWN : y < -0.6f ? View.FOCUS_UP : x > 0.6f ? View.FOCUS_RIGHT : x < -0.6f ? View.FOCUS_LEFT : 0;
        if (dir != 0 && dir != stickDir) move(dir);
        stickDir = dir;
        return true;
    }

    private boolean key(int k, android.view.KeyEvent e) {
        boolean up = e.getAction() == android.view.KeyEvent.ACTION_UP;
        View f = dialog.getCurrentFocus();
        boolean onRow = f != null && rows.contains(f);
        switch (k) {
            case android.view.KeyEvent.KEYCODE_BUTTON_A:
            case android.view.KeyEvent.KEYCODE_DPAD_CENTER:
            case android.view.KeyEvent.KEYCODE_ENTER:
                if (up && e.getRepeatCount() == 0 && !e.isCanceled()) {
                    if (onRow) f.performClick();
                    else if (!rows.isEmpty()) rows.get(0).requestFocusFromTouch();
                }
                return true;
            case android.view.KeyEvent.KEYCODE_BUTTON_B:
            case android.view.KeyEvent.KEYCODE_ESCAPE:
                if (up) dialog.cancel();
                return true;
            case android.view.KeyEvent.KEYCODE_DPAD_UP:
            case android.view.KeyEvent.KEYCODE_DPAD_DOWN:
            case android.view.KeyEvent.KEYCODE_DPAD_LEFT:
            case android.view.KeyEvent.KEYCODE_DPAD_RIGHT:
                if (!up) move(k == android.view.KeyEvent.KEYCODE_DPAD_UP ? View.FOCUS_UP : k == android.view.KeyEvent.KEYCODE_DPAD_DOWN ? View.FOCUS_DOWN
                        : k == android.view.KeyEvent.KEYCODE_DPAD_LEFT ? View.FOCUS_LEFT : View.FOCUS_RIGHT);
                return true;
            default:
                return false;
        }
    }

    /** One-choice picker in the same style; the current value is marked. */
    static void choose(Activity a, String title, String subtitle, String[] labels, int selected, Pick pick) {
        GbSheet s = new GbSheet(a, title, subtitle);
        for (int i = 0; i < labels.length; i++) {
            final int idx = i;
            s.action(labels[i], null, () -> pick.pick(idx));
            s.rows.get(i).setSelected(i == selected);
        }
        s.focusFirst = Math.max(0, selected);
        s.show();
    }

    /** Yes/no question; the safe choice is focused first. */
    public static void confirm(Activity a, String title, String message, String yes, Runnable onYes) {
        confirm(a, title, message, yes, onYes, null);
    }

    public static void confirm(Activity a, String title, String message, String yes, Runnable onYes, Runnable onNo) {
        GbSheet s = new GbSheet(a, title, message);
        final boolean[] decided = {false};
        s.action("Cancelar", null, null);
        s.danger(yes, () -> { decided[0] = true; onYes.run(); });
        s.dialog.setOnDismissListener(d -> { if (!decided[0] && onNo != null) onNo.run(); });
        s.show();
    }

    private LinearLayout row(String label, String value, int color, View.OnClickListener click) {
        java.util.regex.Matcher m = java.util.regex.Pattern.compile("(.+?) \\((.+)\\)").matcher(label);
        if (value == null && m.matches()) { // "Leve (conexão fraca)": what is in brackets is the small text
            label = m.group(1);
            value = m.group(2).substring(0, 1).toUpperCase() + m.group(2).substring(1);
        }
        LinearLayout r = new LinearLayout(act);
        r.setOrientation(LinearLayout.VERTICAL);
        r.setGravity(Gravity.TOP); // icons and labels line up across a row whatever the text length
        r.setMinimumHeight(px(96)); // icon, a label line and a value line: every row the same height, 2 rows fit 360 dp
        r.setPadding(px(13), px(12), px(9), px(8));
        r.setFocusable(true);
        r.setClickable(true);
        r.setOnClickListener(click);
        StateListDrawable sl = new StateListDrawable();
        sl.addState(new int[]{android.R.attr.state_focused}, tile(0x4DFFFFFF, 0x66FFFFFF));
        sl.addState(new int[]{android.R.attr.state_pressed}, tile(0x4DFFFFFF, 0x66FFFFFF));
        sl.addState(new int[]{android.R.attr.state_selected}, tile(ORANGE_SOFT, ORANGE));
        sl.addState(new int[]{}, tile(LINE, LINE));
        r.setBackground(sl);

        android.widget.ImageView icon = new android.widget.ImageView(act);
        icon.setColorFilter(color == DANGER ? DANGER : ORANGE); // the icon files are white: the color is given here
        icon.setVisibility(View.GONE);
        LinearLayout.LayoutParams ilp = new LinearLayout.LayoutParams(px(26), px(26));
        ilp.bottomMargin = px(6);
        r.addView(icon, ilp);
        TextView l = text(label, 14, true, color);
        l.setMaxLines(2);
        r.addView(l);
        TextView v = text(value == null ? "" : value, 12, false, DIM);
        v.setMaxLines(1);
        v.setVisibility(value == null ? View.GONE : View.VISIBLE);
        r.addView(v);
        rows.add(r);
        return r;
    }

    private GradientDrawable tile(int color, int edge) {
        GradientDrawable g = new GradientDrawable();
        g.setColor(color);
        g.setCornerRadius(act.getResources().getDimension(R.dimen.gb_r_button));
        g.setStroke(Math.max(1, px(1)), edge);
        return g;
    }

    private TextView text(String s, int sp, boolean bold, int color) {
        TextView t = new TextView(act);
        t.setText(s);
        t.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        t.setTextColor(color);
        if (bold) t.setTypeface(Typeface.DEFAULT_BOLD);
        return t;
    }

    private int px(int v) {
        return Math.round(v * dp);
    }
}

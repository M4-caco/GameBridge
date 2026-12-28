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
 * PRO2SIR menu: a centered glass card over the blurred screen, same dark gray / orange look
 * as the games screen. Built for the controller: D-pad moves, A picks, B closes (touch works too).
 * Used for every menu in the app instead of Android's generic dialogs.
 */
public final class GbSheet {
    interface Toggle { void set(boolean on); }
    interface Pick { void pick(int index); }

    static final int ORANGE = 0xFFFF6A00, TEXT = 0xFFF2F2F2, DIM = 0xFF9E9E9E, DANGER = 0xFFFF5A4F;

    private final Activity act;
    private final Dialog dialog;
    private final LinearLayout list;
    private final float dp;
    private final List<View> rows = new ArrayList<>();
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
        // glass: translucent panel with a thin light edge over the blurred screen (blur on Android 12+)
        GradientDrawable bg = new GradientDrawable(GradientDrawable.Orientation.TL_BR, new int[]{0xB8262626, 0xCC141414});
        bg.setCornerRadius(px(24));
        bg.setStroke(Math.max(1, px(1)), 0x2EFFFFFF);
        panel.setBackground(bg);
        panel.setPadding(px(26), px(26), px(18), px(18));

        TextView brand = text("", 11, false, DIM);
        SpannableString b = new SpannableString("PRO2SIR");
        b.setSpan(new ForegroundColorSpan(ORANGE), 3, 4, 0);
        brand.setText(b);
        brand.setLetterSpacing(0.15f);
        brand.setTypeface(androidx.core.content.res.ResourcesCompat.getFont(a, R.font.audiowide));
        panel.addView(brand);
        TextView t = text(title == null ? "" : title, 22, true, TEXT);
        t.setPadding(0, px(6), 0, 0);
        t.setMaxLines(2);
        panel.addView(t);
        if (subtitle != null) {
            TextView s = text(subtitle, 13, false, DIM);
            s.setPadding(0, px(4), 0, 0);
            panel.addView(s);
        }

        list = new LinearLayout(a);
        list.setOrientation(LinearLayout.VERTICAL);
        list.setPadding(0, px(18), px(6), 0);
        ScrollView sv = new ScrollView(a);
        sv.setVerticalScrollBarEnabled(false);
        sv.addView(list);
        // wrap the rows, but shrink and scroll when they don't fit on screen
        panel.addView(sv, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, 1));

        TextView hints = text("A  Escolher      B  Voltar", 11, true, 0x99FFFFFF);
        hints.setPadding(0, px(12), 0, 0);
        panel.addView(hints);

        int width = Math.min(px(520), (int) (a.getResources().getDisplayMetrics().widthPixels * 0.6f));
        FrameLayout.LayoutParams plp = new FrameLayout.LayoutParams(width, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER);
        plp.topMargin = plp.bottomMargin = px(20);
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

    /** A row that runs something and closes the menu. */
    GbSheet action(String label, String value, Runnable run) {
        row(label, value, TEXT, v -> { close(); if (run != null) run.run(); });
        return this;
    }

    /** A row that opens another menu or picker (shows › and stays open underneath). */
    GbSheet sub(String label, String value, Runnable open) {
        row(label, (value == null ? "" : value + "  ") + "›", TEXT, v -> {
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

    /** A red row for things that close or lose something. */
    GbSheet danger(String label, Runnable run) {
        row(label, null, DANGER, v -> { close(); run.run(); });
        return this;
    }

    /** An on/off row; stays open so several can be changed in a row. */
    GbSheet toggle(String label, boolean on, Toggle t) {
        final boolean[] state = {on};
        final TextView[] pill = new TextView[1];
        LinearLayout r = row(label, null, TEXT, v -> {
            state[0] = !state[0];
            stylePill(pill[0], state[0]);
            t.set(state[0]);
        });
        pill[0] = text("", 11, true, TEXT);
        pill[0].setGravity(Gravity.CENTER);
        pill[0].setMinWidth(px(64));
        pill[0].setPadding(px(10), px(4), px(10), px(4));
        stylePill(pill[0], on);
        r.addView(pill[0]);
        return this;
    }

    /** Section label between groups of rows. */
    GbSheet header(String label) {
        TextView h = text(label.toUpperCase(), 11, true, DIM);
        h.setLetterSpacing(0.12f);
        h.setPadding(px(12), px(16), 0, px(6));
        list.addView(h);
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

    void show() {
        if (!act.isFinishing()) dialog.show();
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
    private int stickDir; // last up/down of the D-pad hat or left stick, to move once per push

    // Many controllers (the X2 Pro too) send the D-pad as a hat axis, not as keys: move between rows here.
    private boolean motion(android.view.MotionEvent e) {
        if ((e.getSource() & android.view.InputDevice.SOURCE_JOYSTICK) != android.view.InputDevice.SOURCE_JOYSTICK
                || e.getAction() != android.view.MotionEvent.ACTION_MOVE) return false;
        float y = e.getAxisValue(android.view.MotionEvent.AXIS_HAT_Y);
        if (y == 0) y = e.getAxisValue(android.view.MotionEvent.AXIS_Y);
        int dir = y > 0.6f ? 1 : y < -0.6f ? -1 : 0;
        if (dir != 0 && dir != stickDir && !rows.isEmpty()) {
            View f = dialog.getCurrentFocus();
            int i = f == null ? -1 : rows.indexOf(f);
            rows.get(i < 0 ? 0 : Math.max(0, Math.min(rows.size() - 1, i + dir))).requestFocusFromTouch();
        }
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
                if (!onRow && !rows.isEmpty()) {
                    if (!up) rows.get(0).requestFocusFromTouch();
                    return true;
                }
                return false;
            default:
                return false;
        }
    }

    /** One-choice picker in the same style; the current value is marked. */
    static void choose(Activity a, String title, String subtitle, String[] labels, int selected, Pick pick) {
        GbSheet s = new GbSheet(a, title, subtitle);
        for (int i = 0; i < labels.length; i++) {
            final int idx = i;
            s.action(labels[i], i == selected ? "✓" : null, () -> pick.pick(idx));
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
        LinearLayout r = new LinearLayout(act);
        r.setGravity(Gravity.CENTER_VERTICAL);
        r.setMinimumHeight(px(52));
        r.setPadding(px(14), px(6), px(14), px(6));
        r.setFocusable(true);
        r.setClickable(true);
        r.setOnClickListener(click);

        StateListDrawable sl = new StateListDrawable();
        GradientDrawable on = new GradientDrawable();
        on.setColor(0x33FFFFFF);
        on.setCornerRadius(px(12));
        sl.addState(new int[]{android.R.attr.state_focused}, on);
        sl.addState(new int[]{android.R.attr.state_pressed}, on);
        sl.addState(new int[]{}, new ColorDrawable(Color.TRANSPARENT));
        r.setBackground(sl);

        // orange accent bar on the focused row (no border around it)
        View accent = new View(act);
        GradientDrawable ab = new GradientDrawable();
        ab.setColor(ORANGE);
        ab.setCornerRadius(px(2));
        accent.setBackground(ab);
        accent.setVisibility(View.INVISIBLE);
        LinearLayout.LayoutParams alp = new LinearLayout.LayoutParams(px(4), px(22));
        alp.rightMargin = px(12);
        r.addView(accent, alp);
        r.setOnFocusChangeListener((v, f) -> accent.setVisibility(f ? View.VISIBLE : View.INVISIBLE));

        TextView l = text(label, 16, false, color);
        r.addView(l, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        if (value != null) {
            TextView v = text(value, 14, false, DIM);
            v.setPadding(px(10), 0, 0, 0);
            r.addView(v);
        }
        list.addView(r, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        rows.add(r);
        return r;
    }

    private void stylePill(TextView p, boolean on) {
        GradientDrawable g = new GradientDrawable();
        g.setCornerRadius(px(100));
        g.setColor(on ? ORANGE : 0xFF3A3A3A);
        p.setBackground(g);
        p.setText(on ? "LIGADO" : "DESLIGADO");
        p.setTextColor(on ? 0xFF111111 : DIM);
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

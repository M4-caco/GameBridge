package com.limelight;

import android.animation.ValueAnimator;
import android.app.Activity;
import android.app.Dialog;
import android.text.SpannableString;
import android.text.style.ForegroundColorSpan;
import android.view.View;
import android.view.animation.LinearInterpolator;
import android.widget.TextView;

/**
 * PRO2SIR loading screen: the phone slides into the controller, gets clamped, slides out, in a loop.
 * Shown as a full-screen dialog because the video SurfaceView draws above normal views in the game window.
 */
final class GbLoading {
    private final Dialog dialog;
    private final View phone, gripL, gripR;
    private View root;
    private TextView status;
    private boolean frozen; // showing the last image of the stream that is reopening, not the animation
    private final ValueAnimator anim = ValueAnimator.ofFloat(0f, 1f);
    private final float dp;
    java.util.function.BooleanSupplier padShown; // the controller on the screen is showing (Game sets it)

    GbLoading(Activity a, String game) {
        dialog = new Dialog(a, android.R.style.Theme_Black_NoTitleBar_Fullscreen);
        dialog.setContentView(R.layout.gb_loading);
        dialog.setCancelable(true);
        dialog.setOnCancelListener(d -> a.finish()); // Back while connecting leaves, like Moonlight's spinner
        root = dialog.findViewById(R.id.gb_loading);
        phone = dialog.findViewById(R.id.gb_load_phone);
        gripL = dialog.findViewById(R.id.gb_load_grip_l);
        gripR = dialog.findViewById(R.id.gb_load_grip_r);
        status = dialog.findViewById(R.id.gb_load_status);
        dp = a.getResources().getDisplayMetrics().density;

        SpannableString brand = new SpannableString("PRO2SIR");
        brand.setSpan(new ForegroundColorSpan(GbSheet.ORANGE), 3, 4, 0);
        ((TextView) dialog.findViewById(R.id.gb_load_brand)).setText(brand);
        ((TextView) dialog.findViewById(R.id.gb_load_game)).setText(game != null ? game : "");

        anim.setDuration(2600);
        anim.setRepeatCount(ValueAnimator.INFINITE);
        anim.setInterpolator(new LinearInterpolator());
        anim.addUpdateListener(v -> frame((float) v.getAnimatedValue()));
        anim.start();
        dialog.show();
    }

    // Timeline (0..1): slide in, clamp, hold, release, slide out.
    private void frame(float t) {
        float in = ease(t / 0.32f), out = ease((t - 0.84f) / 0.16f);
        float clamp = ease((t - 0.32f) / 0.12f) - ease((t - 0.74f) / 0.10f);
        phone.setTranslationY((-90 * (1 - in) - 90 * out) * dp);
        phone.setAlpha(Math.min(in, 1 - out));
        float gap = (62 - 14 * clamp) * dp;
        gripL.setTranslationX(-gap);
        gripR.setTranslationX(gap);
    }

    private static float ease(float x) {
        x = Math.max(0f, Math.min(1f, x));
        return x * x * (3 - 2 * x);
    }

    /**
     * Stream is up: keep covering the screen until a game is in front on the PC (PRO2SIR there reports
     * when the focused window is still the desktop), so the PC's desktop/wallpaper is never seen.
     * Gives up after 60 s or if the PC doesn't answer; Back closes the cover without leaving the game, and after 8 s
     * a tap or A does too. A Windows dialog in front (a game asking something first) counts as the game.
     */
    void waitForGame(String metricsUrl, String token, boolean showDesktop) {
        if (showDesktop || metricsUrl == null || token == null) {
            hide();
            return;
        }
        setStatus("Abrindo o jogo no PC…");
        dialog.setOnCancelListener(d -> dismiss());
        new Thread(() -> {
            long start = System.currentTimeMillis(), until = start + 60_000;
            int inFront = 0, failures = 0;
            boolean offered = false;
            while (dialog.isShowing() && System.currentTimeMillis() < until && inFront < 2 && failures < 3) {
                org.json.JSONObject m = GbHud.fetch(metricsUrl, token);
                if (m == null) failures++;
                else inFront = m.optBoolean("desktop", false) ? 0 : inFront + 1; // a window asking something counts: the bar in the game explains it
                if (!offered && System.currentTimeMillis() - start > 8_000) { // a game may be waiting on a window on the PC
                    offered = true;
                    root.post(() -> {
                        setStatus("Demorando? O PC pode estar esperando sua resposta numa janela.\nToque ou aperte A para ver a tela do PC.");
                        root.setOnClickListener(v -> hide());
                        dialog.setOnKeyListener((d, k, e) -> {
                            if (k != android.view.KeyEvent.KEYCODE_BUTTON_A) return false;
                            if (e.getAction() == android.view.KeyEvent.ACTION_UP) hide();
                            return true; // down too, so nothing else reacts to this A
                        });
                    });
                }
                try { Thread.sleep(600); } catch (InterruptedException e) { break; }
            }
            root.post(this::hide);
        }, "gb-wait-game").start();
    }

    /** The stream reopens (new quality, or after a drop): the last image stays on the screen with a small note, no loading screen. */
    void freeze(android.graphics.Bitmap last, String note) {
        anim.cancel();
        frozen = true;
        android.content.Context c = dialog.getContext();
        android.widget.FrameLayout box = new android.widget.FrameLayout(c);
        box.setBackgroundColor(0xFF000000);
        android.widget.ImageView iv = new android.widget.ImageView(c);
        iv.setScaleType(android.widget.ImageView.ScaleType.FIT_CENTER);
        iv.setImageBitmap(last);
        box.addView(iv, new android.widget.FrameLayout.LayoutParams(-1, -1));
        TextView chip = new TextView(c);
        chip.setText(note);
        chip.setTextColor(0xFFF4F4F5);
        chip.setTextSize(13);
        chip.setBackgroundResource(R.drawable.gb_glass_btn);
        chip.setPadding((int) (14 * dp), (int) (8 * dp), (int) (14 * dp), (int) (8 * dp));
        android.widget.FrameLayout.LayoutParams lp = new android.widget.FrameLayout.LayoutParams(-2, -2, android.view.Gravity.TOP | android.view.Gravity.CENTER_HORIZONTAL);
        lp.topMargin = (int) (16 * dp);
        box.addView(chip, lp);
        dialog.setContentView(box);
        root = box;
        status = chip;
    }

    void setStatus(String s) {
        if (frozen) return; // the note says what is happening; connection stages would only flicker over the picture
        status.setText(s);
    }

    void hide() {
        if (!dialog.isShowing()) return;
        root.animate().alpha(0f).setStartDelay(150).setDuration(300).withEndAction(() -> { dismiss(); tipOnce(); });
    }

    // The first game image ever on this phone: one hint. With the controller on the screen, where the menu and the sticks
    // are (as the Link's); else that 3 fingers open the keyboard (also in Configurações › Controles e toque).
    private void tipOnce() {
        android.content.Context c = dialog.getContext();
        android.content.SharedPreferences p = android.preference.PreferenceManager.getDefaultSharedPreferences(c);
        if (!c.getPackageManager().hasSystemFeature(android.content.pm.PackageManager.FEATURE_TOUCHSCREEN)) return;
        boolean pad = padShown != null && padShown.getAsBoolean();
        String key = pad ? "gb_tip_pad" : "gb_tip_keyboard";
        if (p.getBoolean(key, false)) return;
        p.edit().putBoolean(key, true).apply();
        android.widget.Toast.makeText(c, pad ? "O botão do PRO2SIR, embaixo no meio, abre o menu. Os analógicos aparecem onde você encostar o dedo."
                : "Dica: toque com 3 dedos na tela para abrir o teclado.", android.widget.Toast.LENGTH_LONG).show();
    }

    void dismiss() {
        anim.cancel();
        if (dialog.isShowing()) dialog.dismiss();
    }
}

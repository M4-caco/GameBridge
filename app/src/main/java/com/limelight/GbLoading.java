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
    private final View root, phone, gripL, gripR;
    private final TextView status;
    private final ValueAnimator anim = ValueAnimator.ofFloat(0f, 1f);
    private final float dp;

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
        brand.setSpan(new ForegroundColorSpan(0xFFFF6A00), 3, 4, 0);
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

    void setStatus(String s) {
        status.setText(s);
    }

    void hide() {
        if (!dialog.isShowing()) return;
        root.animate().alpha(0f).setStartDelay(500).setDuration(350).withEndAction(this::dismiss);
    }

    void dismiss() {
        anim.cancel();
        if (dialog.isShowing()) dialog.dismiss();
    }
}

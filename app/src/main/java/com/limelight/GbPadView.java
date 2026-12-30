package com.limelight;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RectF;
import android.view.KeyEvent;
import android.view.View;

import java.util.HashSet;
import java.util.Set;

/** A drawn controller that lights up what is pressed: buttons, D-pad, sticks and triggers, read straight from Android. */
final class GbPadView extends View {
    final Set<Integer> down = new HashSet<>();
    float lx, ly, rx, ry, lt, rt, hatX, hatY;
    private final Paint fill = new Paint(Paint.ANTI_ALIAS_FLAG), stroke = new Paint(Paint.ANTI_ALIAS_FLAG), label = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final float dp;

    GbPadView(Context c) {
        super(c);
        dp = c.getResources().getDisplayMetrics().density;
        stroke.setStyle(Paint.Style.STROKE);
        stroke.setStrokeWidth(2 * dp);
        stroke.setColor(0x40FFFFFF);
        label.setTextAlign(Paint.Align.CENTER);
        label.setTextSize(12 * c.getResources().getDisplayMetrics().scaledDensity);
        label.setFakeBoldText(true);
    }

    void changed() {
        invalidate();
    }

    private boolean on(int key) {
        return down.contains(key);
    }

    private void button(Canvas c, float x, float y, float r, String text, boolean pressed) {
        fill.setColor(pressed ? GbSheet.ORANGE : 0x33FFFFFF);
        c.drawCircle(x, y, r, fill);
        c.drawCircle(x, y, r, stroke);
        label.setColor(pressed ? GbSheet.ON_ORANGE : GbSheet.TEXT);
        c.drawText(text, x, y + label.getTextSize() / 3, label);
    }

    private void pill(Canvas c, RectF r, String text, boolean pressed, float level) {
        fill.setColor(0x33FFFFFF);
        c.drawRoundRect(r, r.height() / 2, r.height() / 2, fill);
        if (level > 0.02f || pressed) {
            fill.setColor(GbSheet.ORANGE);
            RectF f = new RectF(r.left, r.top, r.left + r.width() * (pressed ? 1 : Math.min(1, level)), r.bottom);
            c.drawRoundRect(f, r.height() / 2, r.height() / 2, fill);
        }
        c.drawRoundRect(r, r.height() / 2, r.height() / 2, stroke);
        label.setColor(GbSheet.TEXT);
        c.drawText(text, r.centerX(), r.centerY() + label.getTextSize() / 3, label);
    }

    private void stick(Canvas c, float x, float y, float r, float sx, float sy, boolean pressed, String text) {
        fill.setColor(0x22FFFFFF);
        c.drawCircle(x, y, r, fill);
        c.drawCircle(x, y, r, stroke);
        button(c, x + sx * r * 0.6f, y + sy * r * 0.6f, r * 0.4f, text, pressed);
    }

    @Override
    protected void onDraw(Canvas c) {
        float w = getWidth(), h = getHeight(), u = Math.min(w / 16, h / 9);
        float cx = w / 2, cy = h / 2;
        // shoulders and triggers
        pill(c, new RectF(cx - 7 * u, cy - 4.3f * u, cx - 3.6f * u, cy - 3.5f * u), "L2", false, lt);
        pill(c, new RectF(cx + 3.6f * u, cy - 4.3f * u, cx + 7 * u, cy - 3.5f * u), "R2", false, rt);
        pill(c, new RectF(cx - 7 * u, cy - 3.2f * u, cx - 3.6f * u, cy - 2.4f * u), "L1", on(KeyEvent.KEYCODE_BUTTON_L1), 0);
        pill(c, new RectF(cx + 3.6f * u, cy - 3.2f * u, cx + 7 * u, cy - 2.4f * u), "R1", on(KeyEvent.KEYCODE_BUTTON_R1), 0);
        // D-pad (keys or hat axes)
        float dx = cx - 5.3f * u, dy = cy - 0.4f * u, s = 0.62f * u;
        button(c, dx, dy - 1.2f * u, s, "▲", on(KeyEvent.KEYCODE_DPAD_UP) || hatY < -0.5f);
        button(c, dx, dy + 1.2f * u, s, "▼", on(KeyEvent.KEYCODE_DPAD_DOWN) || hatY > 0.5f);
        button(c, dx - 1.2f * u, dy, s, "◀", on(KeyEvent.KEYCODE_DPAD_LEFT) || hatX < -0.5f);
        button(c, dx + 1.2f * u, dy, s, "▶", on(KeyEvent.KEYCODE_DPAD_RIGHT) || hatX > 0.5f);
        // face buttons
        float fx = cx + 5.3f * u, fy = cy - 0.4f * u;
        button(c, fx, fy + 1.2f * u, s, "A", on(KeyEvent.KEYCODE_BUTTON_A));
        button(c, fx + 1.2f * u, fy, s, "B", on(KeyEvent.KEYCODE_BUTTON_B));
        button(c, fx - 1.2f * u, fy, s, "X", on(KeyEvent.KEYCODE_BUTTON_X));
        button(c, fx, fy - 1.2f * u, s, "Y", on(KeyEvent.KEYCODE_BUTTON_Y));
        // middle
        pill(c, new RectF(cx - 2.6f * u, cy - 1.6f * u, cx - 0.9f * u, cy - 0.9f * u), "Select", on(KeyEvent.KEYCODE_BUTTON_SELECT) || on(KeyEvent.KEYCODE_BACK), 0);
        pill(c, new RectF(cx + 0.9f * u, cy - 1.6f * u, cx + 2.6f * u, cy - 0.9f * u), "Start", on(KeyEvent.KEYCODE_BUTTON_START) || on(KeyEvent.KEYCODE_MENU), 0);
        button(c, cx, cy - 2.6f * u, 0.55f * u, "◉", on(KeyEvent.KEYCODE_BUTTON_MODE));
        // sticks
        stick(c, cx - 2.4f * u, cy + 2.2f * u, 1.4f * u, lx, ly, on(KeyEvent.KEYCODE_BUTTON_THUMBL), "L3");
        stick(c, cx + 2.4f * u, cy + 2.2f * u, 1.4f * u, rx, ry, on(KeyEvent.KEYCODE_BUTTON_THUMBR), "R3");
    }
}

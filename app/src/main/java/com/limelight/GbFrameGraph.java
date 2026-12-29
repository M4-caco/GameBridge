package com.limelight;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.view.View;

/** Frame time graph for the in-game bar: one bar per frame that arrived from the PC, the last ~4 s. */
final class GbFrameGraph extends View {
    private static final float TOP_MS = 50; // taller bars are clipped; a hitch that long is already obvious
    private final float[] ring = new float[480];
    private int pos, count;
    private float targetMs = 1000f / 60;
    private final Paint bar = new Paint(), line = new Paint(), text = new Paint(Paint.ANTI_ALIAS_FLAG);

    GbFrameGraph(Context c) {
        super(c);
        float dp = c.getResources().getDisplayMetrics().density;
        bar.setStrokeWidth(Math.max(1, dp));
        line.setColor(0x55FFFFFF);
        line.setStrokeWidth(dp);
        text.setColor(GbSheet.DIM);
        text.setTextSize(10 * c.getResources().getDisplayMetrics().scaledDensity);
    }

    void setTargetFps(int fps) {
        if (fps > 0) targetMs = 1000f / fps;
    }

    /** Called on the UI thread with the intervals of the last second. */
    void add(float[] ms) {
        for (float v : ms) {
            ring[pos] = v;
            pos = (pos + 1) % ring.length;
            count = Math.min(count + 1, ring.length);
        }
        invalidate();
    }

    @Override
    protected void onDraw(Canvas c) {
        int w = getWidth(), h = getHeight();
        float pad = text.getTextSize() * 1.3f, gh = h - pad;
        float worst = 0;
        int n = Math.min(count, w); // one bar per pixel at most: newest frames win
        for (int i = 0; i < n; i++) {
            float v = ring[(pos - n + i + ring.length) % ring.length];
            worst = Math.max(worst, v);
            bar.setColor(v > targetMs * 2.5f ? GbSheet.DANGER : GbSheet.TEXT);
            float x = w - n + i;
            c.drawLine(x, h, x, h - Math.min(v, TOP_MS) / TOP_MS * gh, bar);
        }
        float ty = h - Math.min(targetMs, TOP_MS) / TOP_MS * gh;
        c.drawLine(0, ty, w, ty, line);
        c.drawText(count == 0 ? "Frame time: sem dados" : String.format(java.util.Locale.ROOT, "Frame time  pior %.0f ms", worst), 0, text.getTextSize(), text);
    }
}

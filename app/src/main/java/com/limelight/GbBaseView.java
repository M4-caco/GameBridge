package com.limelight;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.LinearGradient;
import android.graphics.Paint;
import android.graphics.RadialGradient;
import android.graphics.RectF;
import android.graphics.Shader;
import android.util.AttributeSet;
import android.view.View;

/**
 * Pedestal under the featured cover: a soft pool of light in the game's color and a thin ring that is
 * bright at the front and fades out at the sides, like a lit display stand.
 */
public class GbBaseView extends View {
    private final Paint pool = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint ring = new Paint(Paint.ANTI_ALIAS_FLAG);
    private int color = GbSheet.ORANGE;

    public GbBaseView(Context c, AttributeSet a) {
        super(c, a);
        ring.setStyle(Paint.Style.STROKE);
    }

    public void setColor(int c) {
        color = c;
        invalidate();
    }

    @Override
    protected void onDraw(Canvas cv) {
        float w = getWidth(), h = getHeight(), cx = w / 2, cy = h / 2;
        if (w == 0 || h == 0) {
            return;
        }
        // Pool of light: an ellipse drawn as a radial gradient squashed vertically
        cv.save();
        cv.scale(1f, h / w, cx, cy);
        pool.setShader(new RadialGradient(cx, cy, w / 2,
                new int[]{withAlpha(color, 150), withAlpha(color, 60), 0},
                new float[]{0f, 0.45f, 1f}, Shader.TileMode.CLAMP));
        cv.drawCircle(cx, cy, w / 2, pool);
        cv.restore();

        // Ring: several strokes fake a glow; a horizontal gradient fades it at the sides
        RectF oval = new RectF(w * 0.14f, h * 0.22f, w * 0.86f, h * 0.78f);
        float dp = getResources().getDisplayMetrics().density;
        float[] widths = {6 * dp, 3 * dp, 1.2f * dp};
        int[] alphas = {35, 70, 230};
        for (int i = 0; i < widths.length; i++) {
            ring.setStrokeWidth(widths[i]);
            ring.setShader(new LinearGradient(oval.left, 0, oval.right, 0,
                    new int[]{0, withAlpha(Color.WHITE, alphas[i]), 0},
                    new float[]{0f, 0.5f, 1f}, Shader.TileMode.CLAMP));
            cv.drawArc(oval, 10, 160, false, ring); // front half: the bright, visible part
            ring.setShader(new LinearGradient(oval.left, 0, oval.right, 0,
                    new int[]{0, withAlpha(Color.WHITE, alphas[i] / 4), 0},
                    new float[]{0f, 0.5f, 1f}, Shader.TileMode.CLAMP));
            cv.drawArc(oval, 190, 160, false, ring); // back half: faint, mostly behind the cover
        }
    }

    private static int withAlpha(int c, int a) {
        return (c & 0x00FFFFFF) | (a << 24);
    }
}

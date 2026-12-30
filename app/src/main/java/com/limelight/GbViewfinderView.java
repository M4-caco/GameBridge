package com.limelight;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.Rect;
import android.graphics.RectF;
import android.util.AttributeSet;
import android.util.TypedValue;

import com.journeyapps.barcodescanner.ViewfinderView;

/**
 * PRO2SIR scanner frame: dark mask around a slightly lighter square with a thin orange border,
 * and a hint above it. Replaces zxing's laser/viewfinder drawing.
 */
public class GbViewfinderView extends ViewfinderView {
    private final Paint mask = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint inside = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint border = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Paint text = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final float radius;

    public GbViewfinderView(Context context, AttributeSet attrs) {
        super(context, attrs);
        float dp = TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, 1, getResources().getDisplayMetrics());
        radius = 18 * dp;
        mask.setColor(0xCC000000 | (GbSheet.FLOOR & 0xFFFFFF));
        inside.setColor(0x26FFFFFF); // "mais claro" than the mask: the camera image shows through brighter
        border.setColor(GbSheet.ORANGE);
        border.setStyle(Paint.Style.STROKE);
        border.setStrokeWidth(2 * dp);
        text.setColor(GbSheet.TEXT);
        text.setTextSize(16 * TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_SP, 1, getResources().getDisplayMetrics()));
        text.setTextAlign(Paint.Align.CENTER);
        text.setFakeBoldText(true);
    }

    @Override
    public void onDraw(Canvas canvas) {
        refreshSizes();
        Rect frame = framingRect;
        if (frame == null) {
            return;
        }
        RectF r = new RectF(frame);
        Path hole = new Path();
        hole.setFillType(Path.FillType.EVEN_ODD);
        hole.addRect(0, 0, getWidth(), getHeight(), Path.Direction.CW);
        hole.addRoundRect(r, radius, radius, Path.Direction.CW);
        canvas.drawPath(hole, mask);
        canvas.drawRoundRect(r, radius, radius, inside);
        canvas.drawRoundRect(r, radius, radius, border);
        canvas.drawText("Coloque o QR code do PC aqui", r.centerX(), r.top - text.getTextSize() * 1.4f, text);
    }
}

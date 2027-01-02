package com.limelight;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.BlurMaskFilter;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.PorterDuff;
import android.graphics.PorterDuffXfermode;
import android.graphics.RectF;
import android.view.KeyEvent;
import android.view.View;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.util.Arrays;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Pattern;

/**
 * The tester: the controller's picture in the middle and each stick's X/Y on its side. In the picture each piece moves and lights with what is pressed, and the rest never changes.
 * Same pieces and movements as the Link's (site/padview.js); the pictures are site/pads, shipped as assets (app/build.gradle).
 */
final class GbPadView extends View {
    final Set<Integer> down = new HashSet<>();
    float lx, ly, rx, ry, lt, rt, hatX, hatY;

    private static final int FIRE = 0xFFFF6600, GLOW = 12;
    // the browser's standard order, the pictures' names; the cross also comes as hat axes and the triggers as axes
    private static final int[] KEYS = {KeyEvent.KEYCODE_BUTTON_A, KeyEvent.KEYCODE_BUTTON_B, KeyEvent.KEYCODE_BUTTON_X, KeyEvent.KEYCODE_BUTTON_Y,
            KeyEvent.KEYCODE_BUTTON_L1, KeyEvent.KEYCODE_BUTTON_R1, KeyEvent.KEYCODE_BUTTON_L2, KeyEvent.KEYCODE_BUTTON_R2,
            KeyEvent.KEYCODE_BUTTON_SELECT, KeyEvent.KEYCODE_BUTTON_START, KeyEvent.KEYCODE_BUTTON_THUMBL, KeyEvent.KEYCODE_BUTTON_THUMBR,
            KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_DPAD_DOWN, KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_DPAD_RIGHT,
            KeyEvent.KEYCODE_BUTTON_MODE, KeyEvent.KEYCODE_MEDIA_RECORD};
    private static final int[] FLAT = {4, 5, 0, 1, 2, 3, 8, 9, 16, 17}, CROSS = {12, 13, 14, 15};

    static final List<String> MODELS = Arrays.asList("tele", "lado", "desl");
    private static final String[][] TOP = {{"A", "B", "X", "Y", "L1", "R1", "L2", "R2"}, {"✕", "○", "□", "△", "L1", "R1", "L2", "R2"}, {"A", "B", "X", "Y", "LB", "RB", "LT", "RT"}};
    private static final String[] REST = {"Select", "Start", "L3", "R3", "↑", "↓", "←", "→", "Guide", "Captura"};
    private static final Pattern PHONE = Pattern.compile("backbone|kishi|gamevice|leadjoy|mg-x|\\batom\\b", Pattern.CASE_INSENSITIVE),
            NOT_PHONE = Pattern.compile("\\b(g[3-7]|t\\d)|nova|cyclone|kaleid|tegenaria|tarantula", Pattern.CASE_INSENSITIVE),
            SONY = Pattern.compile("dualsense|dualshock|\\bps[45]\\b", Pattern.CASE_INSENSITIVE);

    private final Map<String, Bitmap> img = new HashMap<>(), glow = new HashMap<>();
    private final Map<String, float[]> pos = new HashMap<>();
    private final float[] b = new float[KEYS.length], ax = new float[4];
    private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.FILTER_BITMAP_FLAG), cut = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.FILTER_BITMAP_FLAG),
            ring = new Paint(Paint.ANTI_ALIAS_FLAG), line = new Paint(Paint.ANTI_ALIAS_FLAG), label = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final RectF r = new RectF();
    private String model;
    private int w0, h0, sink; // the picture's size, and how far a trigger goes down
    private final float dp, sp;
    private static final Locale PT = new Locale("pt", "BR");

    GbPadView(Context c) {
        super(c);
        dp = c.getResources().getDisplayMetrics().density;
        sp = c.getResources().getDisplayMetrics().scaledDensity;
        cut.setXfermode(new PorterDuffXfermode(PorterDuff.Mode.DST_IN));
        ring.setStyle(Paint.Style.STROKE);
        ring.setColor(FIRE);
        label.setColor(FIRE);
        label.setTextSize(42);
        label.setFakeBoldText(true);
        setContentDescription("Desenho do controle: cada peça se mexe e acende quando você aperta");
    }

    /** Which picture a controller gets, by its name and vendor: the same rules as modelOf in site/padview.js. */
    static String modelOf(String name, int vendor) {
        if (PHONE.matcher(name).find() || vendor == 0x358a || vendor == 0x27f8 || gameSir(name, vendor) && !NOT_PHONE.matcher(name).find()) return "tele";
        return vendor == 0x054c || SONY.matcher(name).find() ? "lado" : "desl";
    }

    static boolean gameSir(String name, int vendor) {
        return vendor == 0x3537 || name.toLowerCase(Locale.ROOT).contains("gamesir");
    }

    void use(String m) {
        if (m.equals(model)) return;
        model = m;
        img.clear();
        glow.clear();
        pos.clear();
        try {
            load(getContext(), m + "/");
        } catch (Exception e) { // the list beside it still says what is pressed
            LimeLog.warning("Desenho do controle: " + e);
            img.clear();
        }
        invalidate();
    }

    boolean isModel(String m) {
        return m.equals(model);
    }

    /** What the picture in use has written on this key, as NAMES in site/padview.js; null: it isn't there. */
    String nameOf(int key) {
        if (key == KeyEvent.KEYCODE_BUTTON_1 && "lado".equals(model)) return "Touchpad";
        for (int n = 0; n < KEYS.length; n++) if (KEYS[n] == key) return n < 8 ? TOP[Math.max(0, MODELS.indexOf(model))][n] : REST[n - 8];
        return null;
    }

    private void load(Context c, String dir) throws Exception {
        JSONObject at;
        try (InputStream in = c.getAssets().open(dir + "pos.json"); ByteArrayOutputStream out = new ByteArrayOutputStream()) {
            byte[] buf = new byte[4096];
            for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
            at = new JSONObject(out.toString("UTF-8"));
        }
        JSONObject m = (JSONObject) at.remove("_");
        w0 = m.getJSONArray("size").getInt(0);
        h0 = m.getJSONArray("size").getInt(1);
        sink = m.getInt("down");
        for (String k : new String[]{"s0", "s2", "percent"}) pos.put("_" + k, floats(m.getJSONArray(k)));
        img.put("fundo", bitmap(c, dir + "fundo.webp"));
        Paint blur = new Paint();
        blur.setMaskFilter(new BlurMaskFilter(GLOW * 2, BlurMaskFilter.Blur.NORMAL));
        for (java.util.Iterator<String> it = at.keys(); it.hasNext(); ) {
            String k = it.next();
            Bitmap i = bitmap(c, dir + k + ".webp");
            img.put(k, i);
            pos.put(k, floats(at.getJSONArray(k)));
            if (k.endsWith("x")) {
                int[] off = new int[2];
                glow.put(k, i.extractAlpha(blur, off));
                pos.put("*" + k, new float[]{off[0], off[1]});
            }
        }
    }

    private static float[] floats(JSONArray a) throws Exception {
        float[] f = new float[a.length()];
        for (int i = 0; i < f.length; i++) f[i] = (float) a.getDouble(i);
        return f;
    }

    private static Bitmap bitmap(Context c, String name) throws Exception {
        try (InputStream in = c.getAssets().open(name)) {
            Bitmap i = BitmapFactory.decodeStream(in);
            if (i == null) throw new java.io.IOException(name);
            return i;
        }
    }

    void changed() {
        invalidate();
    }

    private float wanted(int n) {
        boolean key = down.contains(KEYS[n]);
        switch (n) {
            case 6: return lt > .01f ? lt : key ? 1 : 0;
            case 7: return rt > .01f ? rt : key ? 1 : 0;
            case 8: return key || down.contains(KeyEvent.KEYCODE_BACK) ? 1 : 0;
            case 9: return key || down.contains(KeyEvent.KEYCODE_MENU) ? 1 : 0;
            case 12: return key || hatY < -.5f ? 1 : 0;
            case 13: return key || hatY > .5f ? 1 : 0;
            case 14: return key || hatX < -.5f ? 1 : 0;
            case 15: return key || hatX > .5f ? 1 : 0;
            case 17: return key || "lado".equals(model) && down.contains(KeyEvent.KEYCODE_BUTTON_1) ? 1 : 0; // the touchpad
            default: return key ? 1 : 0;
        }
    }

    /** Goes softly to where it should be; returns whether it still has to move. */
    private static boolean near(float[] now, int i, float want, float k) {
        now[i] = Math.abs(want - now[i]) < .004f ? want : now[i] + (want - now[i]) * k;
        return now[i] != want;
    }

    private void put(Canvas c, String k, float v, float dx, float dy, float size) {
        if (v < .01f) return;
        Bitmap i = img.get(k);
        float[] p = pos.get(k);
        float x = p[0] + dx, y = p[1] + dy;
        c.save();
        c.scale(size, size, x + i.getWidth() / 2f, y + i.getHeight() / 2f);
        Bitmap g = glow.get(k);
        if (g != null) {
            float[] o = pos.get("*" + k);
            paint.setColor(FIRE);
            paint.setAlpha(Math.round(200 * v * v));
            c.drawBitmap(g, x + o[0], y + o[1], paint);
        }
        paint.setColor(0xFF000000);
        paint.setAlpha(Math.round(255 * v));
        c.drawBitmap(i, x, y, paint);
        c.restore();
    }

    private void trigger(Canvas c, int n) { // goes down behind the shoulder button: kept inside its own outline
        float v = b[n];
        Bitmap i = img.get("" + n);
        float[] p = pos.get("" + n);
        r.set(p[0], p[1], p[0] + i.getWidth(), p[1] + i.getHeight());
        int layer = c.saveLayer(r, null);
        paint.setColor(0xFF000000);
        c.drawBitmap(i, p[0], p[1] + v * sink, paint);
        if (v > .01f) {
            paint.setAlpha(Math.round(255 * (.25f + v * .75f)));
            c.drawBitmap(img.get(n + "x"), p[0], p[1] + v * sink, paint);
        }
        c.drawBitmap(i, p[0], p[1], cut);
        c.restoreToCount(layer);
    }

    private void stick(Canvas c, String k, float sx, float sy, float v) {
        float x = pos.get("_" + k)[0], y = pos.get("_" + k)[1], on = Math.max(Math.min(1, (float) Math.hypot(sx, sy) * 3 - .15f), v);
        if (on > .01f) {
            for (int w = 25; w >= 9; w -= 8) { // a soft edge around it
                ring.setStrokeWidth(w);
                ring.setAlpha(Math.round(on * (w == 9 ? 255 : 46)));
                c.drawCircle(x, y, 85, ring);
            }
        }
        Bitmap i = img.get(k);
        float w = i.getWidth() * (1 - v * .06f), h = i.getHeight() * (1 - v * .06f);
        r.set(x + sx * 22 - w / 2, y + 6 + sy * 22 - h / 2 + v * 3, 0, 0);
        r.right = r.left + w;
        r.bottom = r.top + h;
        paint.setColor(0xFF000000);
        c.drawBitmap(i, null, r, paint);
    }

    private void plot(Canvas c, float x, float side, String name, float ax, float ay) { // what the controller says, as it is
        float q = Math.min(side * .44f, 56 * dp), y = getHeight() / 2f - 24 * dp;
        line.setColor(GbSheet.LINE_STRONG);
        line.setStyle(Paint.Style.STROKE);
        line.setStrokeWidth(1.5f * dp);
        c.drawCircle(x, y, q, line);
        c.drawLine(x - q, y, x + q, y, line);
        c.drawLine(x, y - q, x, y + q, line);
        line.setStyle(Paint.Style.FILL);
        line.setColor(FIRE);
        c.drawCircle(x + ax * q, y + ay * q, 6 * dp, line);
        line.setTextAlign(Paint.Align.CENTER);
        line.setTextSize(12 * sp);
        line.setColor(GbSheet.DIM);
        c.drawText(name, x, y + q + 20 * dp, line);
        line.setTextSize(14 * sp);
        line.setColor(GbSheet.TEXT);
        c.drawText(String.format(PT, "X %.2f", Math.abs(ax) < .005f ? 0 : ax), x, y + q + 39 * dp, line);
        c.drawText(String.format(PT, "Y %.2f", Math.abs(ay) < .005f ? 0 : ay), x, y + q + 57 * dp, line);
    }

    private void percent(Canvas c, float v, float x, float y, Paint.Align side) {
        int n = Math.round(v * 100);
        label.setTextAlign(side);
        if (n > 0) c.drawText(n + "%" + (n > 98 ? " máx." : ""), x, y + 14, label);
    }

    @Override
    protected void onDraw(Canvas c) {
        boolean moving = false;
        for (int n = 0; n < b.length; n++) moving |= near(b, n, wanted(n), wanted(n) > b[n] ? .5f : .26f);
        float[] want = {lx, ly, rx, ry};
        for (int n = 0; n < 4; n++) moving |= near(ax, n, Math.abs(want[n]) < .04f ? 0 : want[n], .42f);

        float side = Math.min(getWidth() * .17f, 150 * dp);
        plot(c, side / 2, side, "Analógico esquerdo", lx, ly);
        plot(c, getWidth() - side / 2, side, "Analógico direito", rx, ry);
        if (img.isEmpty()) return;
        c.save();
        float s = Math.min((getWidth() - 2 * side - 24 * dp) / w0, getHeight() / (float) h0);
        c.translate((getWidth() - w0 * s) / 2, (getHeight() - h0 * s) / 2);
        c.scale(s, s);
        paint.setColor(0xFF000000);
        c.drawBitmap(img.get("fundo"), 0, 0, paint);
        trigger(c, 6);
        trigger(c, 7);
        for (int n : FLAT) {
            if (!img.containsKey("" + n)) continue; // not drawn on this one: the list still names it
            boolean big = img.get("" + n).getWidth() > 150;
            float dy = b[n] * (big ? 5 : 3), size = 1 - b[n] * (big ? .012f : .06f);
            put(c, "" + n, 1, 0, dy, size);
            put(c, n + "x", b[n], 0, dy, size);
        }
        float dx = (b[15] - b[14]) * 2, dy = b[13] * 3 - b[12] * 2 + (b[14] + b[15]) * 2;
        put(c, "cruz", 1, dx, dy, 1);
        for (int n : CROSS) put(c, n + "x", b[n], dx, dy, 1);
        stick(c, "s0", ax[0], ax[1], b[10]);
        stick(c, "s2", ax[2], ax[3], b[11]);
        float[] p = pos.get("_percent");
        percent(c, b[6], p[0], p[2], Paint.Align.LEFT);
        percent(c, b[7], p[1], p[2], Paint.Align.RIGHT);
        c.restore();
        if (moving) postInvalidateOnAnimation();
    }
}

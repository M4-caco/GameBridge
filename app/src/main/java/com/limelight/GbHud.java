package com.limelight;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.SharedPreferences;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.preference.PreferenceManager;
import android.text.SpannableStringBuilder;
import android.text.Spanned;
import android.text.style.ForegroundColorSpan;
import android.text.style.StyleSpan;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.TextView;

import org.json.JSONObject;

import java.net.HttpURLConnection;
import java.net.URL;
import java.util.Scanner;

/**
 * PRO2SIR in-game performance bar: FPS and 1% low measured on the phone, GPU/CPU/RAM from the PC
 * (PRO2SIR on the PC serves them on the LAN; the token came with the pairing QR).
 * Holding Select opens a menu to choose what is shown.
 */
final class GbHud {
    static final String ON = "gb_hud", FPS = "gb_hud_fps", LOW = "gb_hud_low", GPU = "gb_hud_gpu", CPU = "gb_hud_cpu", RAM = "gb_hud_ram";
    static final String[] KEYS = {FPS, LOW, GPU, CPU, RAM};
    static final String[] LABELS = {"FPS", "1% low", "GPU (temperatura e uso)", "CPU (temperatura e uso)", "Memória do PC"};

    private final Activity act;
    private final SharedPreferences prefs;
    private final TextView bar;
    private final String metricsUrl, token;
    private volatile JSONObject pc;
    private volatile boolean running = true;
    private float fps = -1, low = -1;

    GbHud(Activity a, FrameLayout root, String host, String pcUuid) {
        act = a;
        prefs = PreferenceManager.getDefaultSharedPreferences(a);
        token = token(prefs, pcUuid);
        metricsUrl = url(prefs, host, pcUuid);

        float dp = a.getResources().getDisplayMetrics().density;
        bar = new TextView(a);
        bar.setTextSize(TypedValue.COMPLEX_UNIT_SP, 12);
        bar.setTypeface(Typeface.MONOSPACE);
        bar.setTextColor(0xFFF2F2F2);
        bar.setPadding(Math.round(10 * dp), Math.round(4 * dp), Math.round(10 * dp), Math.round(4 * dp));
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(0x99000000);
        bg.setCornerRadius(8 * dp);
        bar.setBackground(bg);
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP | Gravity.START);
        lp.setMargins(Math.round(12 * dp), Math.round(8 * dp), 0, 0);
        root.addView(bar, lp);
        refreshVisibility();

        new Thread(this::pollPc, "gb-hud").start();
    }

    static String token(SharedPreferences prefs, String pcUuid) {
        return prefs.getString("gb_mtok_" + pcUuid, null);
    }

    static String url(SharedPreferences prefs, String host, String pcUuid) {
        return host == null ? null : "http://" + (host.contains(":") ? "[" + host + "]" : host) + ":"
                + prefs.getString("gb_mport_" + pcUuid, "47996") + "/metrics";
    }

    /** One request to PRO2SIR on the PC; null when it doesn't answer. */
    static JSONObject fetch(String metricsUrl, String token) {
        try {
            HttpURLConnection c = (HttpURLConnection) new URL(metricsUrl).openConnection();
            c.setConnectTimeout(1500);
            c.setReadTimeout(1500);
            c.setRequestProperty("X-GB-Token", token);
            try (Scanner s = new Scanner(c.getInputStream()).useDelimiter("\\A")) {
                return new JSONObject(s.hasNext() ? s.next() : "{}");
            }
        } catch (Exception e) {
            return null;
        }
    }

    // Called once a second by the decoder with what the phone measured.
    void onStats(float fps, float onePercentLow) {
        this.fps = fps;
        this.low = onePercentLow;
        act.runOnUiThread(this::render);
    }

    void stop() {
        running = false;
    }

    private void pollPc() {
        while (running) {
            if (token != null && metricsUrl != null && prefs.getBoolean(ON, true)) {
                pc = fetch(metricsUrl, token);
            }
            try {
                Thread.sleep(2000);
            } catch (InterruptedException e) {
                return;
            }
        }
    }

    private void render() {
        if (!prefs.getBoolean(ON, true)) return;
        SpannableStringBuilder sb = new SpannableStringBuilder();
        JSONObject p = pc;
        if (prefs.getBoolean(FPS, true)) item(sb, "FPS", fps < 0 ? "—" : String.valueOf(Math.round(fps)));
        if (prefs.getBoolean(LOW, true)) item(sb, "1%", low < 0 ? "—" : String.valueOf(Math.round(low)));
        if (prefs.getBoolean(GPU, true)) item(sb, "GPU", num(p, "gpuTemp", "°") + " " + num(p, "gpuUse", "%"));
        if (prefs.getBoolean(CPU, true)) {
            int ct = p == null ? -1 : p.optInt("cpuTemp", -1); // only when LibreHardwareMonitor runs on the PC
            item(sb, "CPU", (ct >= 0 ? ct + "° " : "") + num(p, "cpuUse", "%"));
        }
        if (prefs.getBoolean(RAM, true)) {
            double used = p == null ? -1 : p.optDouble("ramUsedGB", -1);
            item(sb, "RAM", used < 0 ? "—" : String.format(java.util.Locale.ROOT, "%.1f GB", used));
        }
        bar.setText(sb);
        bar.setVisibility(sb.length() == 0 ? android.view.View.GONE : android.view.View.VISIBLE);
    }

    private static String num(JSONObject p, String key, String unit) {
        int v = p == null ? -1 : p.optInt(key, -1);
        return v < 0 ? "—" : v + unit;
    }

    private static void item(SpannableStringBuilder sb, String label, String value) {
        if (sb.length() > 0) sb.append("  |  ");
        int s = sb.length();
        sb.append(label).append(' ');
        sb.setSpan(new ForegroundColorSpan(0xFFFF6A00), s, sb.length(), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        int v = sb.length();
        sb.append(value);
        sb.setSpan(new StyleSpan(Typeface.BOLD), v, sb.length(), Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
    }

    void refreshVisibility() {
        bar.setVisibility(prefs.getBoolean(ON, true) ? android.view.View.VISIBLE : android.view.View.GONE);
        render();
    }

    /** Menu opened by holding Select: choose what the bar shows. Works with the controller (D-pad + A). */
    void showMenu() {
        String[] items = new String[KEYS.length + 1];
        boolean[] checked = new boolean[items.length];
        items[0] = "Mostrar a barra";
        checked[0] = prefs.getBoolean(ON, true);
        for (int i = 0; i < KEYS.length; i++) {
            items[i + 1] = LABELS[i];
            checked[i + 1] = prefs.getBoolean(KEYS[i], true);
        }
        String note = token == null ? "\n\nPara ver GPU, CPU e memória do PC, pareie de novo pelo QR code." : "";
        new AlertDialog.Builder(act)
                .setTitle("Barra de desempenho")
                .setMultiChoiceItems(items, checked, (d, which, on) -> {
                    prefs.edit().putBoolean(which == 0 ? ON : KEYS[which - 1], on).apply();
                    refreshVisibility();
                })
                .setPositiveButton("Fechar", null)
                .setNeutralButton(token == null ? "Por que só o FPS?" : null, token == null ? (d, w) ->
                        new AlertDialog.Builder(act).setMessage(note.trim()).setPositiveButton("OK", null).show() : null)
                .show();
    }
}

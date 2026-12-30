package com.limelight;

import android.app.Activity;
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

import com.limelight.preferences.PreferenceConfiguration;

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
    static final String ON = "gb_hud", FPS = "gb_hud_fps", LOW = "gb_hud_low", GPU = "gb_hud_gpu", CPU = "gb_hud_cpu", RAM = "gb_hud_ram",
            PING = "gb_hud_ping", LAT = "gb_hud_lat", LOSS = "gb_hud_loss", RX = "gb_hud_rx", GRAPH = "gb_hud_graph";
    // Celular, then transmissão, then PC.
    static final String[] KEYS = {FPS, LOW, GRAPH, PING, LAT, LOSS, RX, GPU, CPU, RAM};
    static final String[] LABELS = {"FPS", "1% low", "Gráfico de frame time", "Ping (rede, ida e volta)", "Atraso total (estimado)",
            "Quadros perdidos na rede", "Dados recebidos (Mbps)", "GPU (temperatura e uso)", "CPU (temperatura e uso)", "Memória do PC"};

    /** Whether the bar shows this item; the ones added in 1.0.168 start off, so the bar doesn't grow by itself. */
    static boolean shown(SharedPreferences p, String key) {
        return p.getBoolean(key, !(key.equals(LOSS) || key.equals(RX) || key.equals(GRAPH)));
    }

    private final Activity act;
    private final SharedPreferences prefs;
    private final TextView bar;
    private final GbFrameGraph graph;
    private final TextView ask; // a Windows window on the PC is asking something: says so until it goes away
    private final String metricsUrl, token;
    private volatile JSONObject pc;
    private volatile boolean running = true;
    private float fps = -1, low = -1;
    private int ping = -1, lat = -1, rx = -1;
    private float loss = -1;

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
        graph = new GbFrameGraph(a);
        graph.setTargetFps(PreferenceConfiguration.readPreferences(a).fps);
        FrameLayout.LayoutParams gp = new FrameLayout.LayoutParams(Math.round(200 * dp), Math.round(44 * dp), Gravity.TOP | Gravity.START);
        gp.setMargins(Math.round(14 * dp), Math.round(36 * dp), 0, 0);
        root.addView(graph, gp);
        ask = new TextView(a);
        ask.setTextSize(TypedValue.COMPLEX_UNIT_SP, 14);
        ask.setTextColor(GbSheet.TEXT);
        ask.setGravity(Gravity.CENTER);
        ask.setPadding(Math.round(16 * dp), Math.round(8 * dp), Math.round(16 * dp), Math.round(8 * dp));
        GradientDrawable abg = new GradientDrawable();
        abg.setColor(0xCC181818);
        abg.setStroke(Math.max(1, Math.round(dp)), 0x24FFFFFF);
        abg.setCornerRadius(18 * dp);
        ask.setBackground(abg);
        ask.setVisibility(android.view.View.GONE);
        FrameLayout.LayoutParams alp = new FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP | Gravity.CENTER_HORIZONTAL);
        alp.topMargin = Math.round(12 * dp);
        root.addView(ask, alp);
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

    private static volatile String lastUrl, lastToken; // the PC that answered last, for the settings screen

    /** One request to PRO2SIR on the PC; null when it doesn't answer. */
    static JSONObject fetch(String metricsUrl, String token) {
        try {
            HttpURLConnection c = open(metricsUrl, sign(token, "metrics"));
            try (Scanner s = new Scanner(c.getInputStream()).useDelimiter("\\A")) {
                JSONObject m = new JSONObject(s.hasNext() ? s.next() : "{}");
                lastUrl = metricsUrl;
                lastToken = token;
                return m;
            }
        } catch (Exception e) {
            return null;
        }
    }

    /** What the PC that answered last says now. */
    static JSONObject last() {
        return lastUrl == null ? null : fetch(lastUrl, lastToken);
    }

    /** Changes a setting of that PC ("keep" its monitors on, "night": lights off) at once; false when it didn't work. */
    static boolean set(String what, boolean on) {
        JSONObject m = last(); // brings the number the change is signed with
        if (m == null || m.optString("nonce").isEmpty()) return false;
        try {
            String body = new JSONObject().put("what", what).put("on", on).toString();
            HttpURLConnection c = open(lastUrl.replace("/metrics", "/set"), sign(lastToken, "set " + m.getString("nonce") + " " + body));
            c.setReadTimeout(15_000); // the monitors take a while
            c.setDoOutput(true);
            c.getOutputStream().write(body.getBytes("UTF-8"));
            return c.getResponseCode() == 200;
        } catch (Exception e) {
            return false;
        }
    }

    private static HttpURLConnection open(String url, String signed) throws java.io.IOException {
        HttpURLConnection c = (HttpURLConnection) new URL(url).openConnection();
        c.setConnectTimeout(1500);
        c.setReadTimeout(1500);
        c.setRequestProperty("X-GB-Sign", signed);
        return c;
    }

    // The token itself never travels: see metricsHandler in host/metrics.go.
    static String sign(String token, String what) throws java.security.GeneralSecurityException {
        javax.crypto.Mac mac = javax.crypto.Mac.getInstance("HmacSHA256");
        mac.init(new javax.crypto.spec.SecretKeySpec(token.getBytes(java.nio.charset.StandardCharsets.UTF_8), "HmacSHA256"));
        StringBuilder hex = new StringBuilder();
        for (byte b : mac.doFinal(what.getBytes(java.nio.charset.StandardCharsets.UTF_8))) hex.append(String.format("%02x", b));
        return hex.toString();
    }

    // Called once a second by the decoder with what the phone measured.
    void onStats(float fps, float onePercentLow, int pingMs, int latencyMs, float lossPct, int rxKbps) {
        this.fps = fps;
        this.low = onePercentLow;
        this.ping = pingMs;
        this.lat = latencyMs;
        this.loss = lossPct;
        this.rx = rxKbps;
        act.runOnUiThread(this::render);
    }

    void onFrameTimes(float[] ms) {
        if (!prefs.getBoolean(ON, true) || !shown(prefs, GRAPH)) return; // no UI work for a graph that isn't shown
        act.runOnUiThread(() -> graph.add(ms));
    }

    /** How many screens the PC has (monitors plus the virtual one); 0 when PRO2SIR on the PC hasn't answered. */
    int displays() {
        JSONObject p = pc;
        return p == null ? 0 : p.optInt("displays", 0);
    }

    /** A setting of the PC as it said last: null when it doesn't answer or doesn't know it. */
    Boolean pcSetting(String what) {
        JSONObject p = pc;
        return p == null || !p.has(what) ? null : (Boolean) p.optBoolean(what);
    }

    Integer pcInt(String what) {
        JSONObject p = pc;
        return p == null || !p.has(what) ? null : p.optInt(what);
    }

    void stop() {
        running = false;
    }

    private void pollPc() {
        while (running) {
            if (token != null && metricsUrl != null) { // also when the bar is off: "Trocar de tela" uses it
                pc = fetch(metricsUrl, token);
                act.runOnUiThread(this::renderAsk);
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
        if (shown(prefs, FPS)) item(sb, "FPS", fps < 0 ? "—" : String.valueOf(Math.round(fps)));
        if (shown(prefs, LOW)) item(sb, "1%", low < 0 ? "—" : String.valueOf(Math.round(low)));
        if (shown(prefs, PING)) item(sb, "PING", ping < 0 ? "—" : ping + " ms");
        if (shown(prefs, LAT)) item(sb, "ATRASO", lat < 0 ? "—" : "~" + lat + " ms");
        if (shown(prefs, LOSS)) item(sb, "PERDA", loss < 0 ? "—" : String.format(java.util.Locale.ROOT, "%.1f%%", loss));
        if (shown(prefs, RX)) item(sb, "REDE", rx < 0 ? "—" : String.format(java.util.Locale.ROOT, "%.1f Mbps", rx / 1000f));
        if (shown(prefs, GPU)) item(sb, "GPU", num(p, "gpuTemp", "°") + " " + num(p, "gpuUse", "%"));
        if (shown(prefs, CPU)) {
            int ct = p == null ? -1 : p.optInt("cpuTemp", -1); // only when LibreHardwareMonitor runs on the PC
            item(sb, "CPU", (ct >= 0 ? ct + "° " : "") + num(p, "cpuUse", "%"));
        }
        if (shown(prefs, RAM)) {
            double used = p == null ? -1 : p.optDouble("ramUsedGB", -1);
            item(sb, "RAM", used < 0 ? "—" : String.format(java.util.Locale.ROOT, "%.1f GB", used));
        }
        bar.setText(sb);
        bar.setVisibility(sb.length() == 0 ? android.view.View.GONE : android.view.View.VISIBLE);
        graph.setVisibility(shown(prefs, GRAPH) ? android.view.View.VISIBLE : android.view.View.GONE);
    }

    private void renderAsk() {
        JSONObject p = pc;
        String d = p == null ? "" : p.optString("dialog", "");
        if (!d.isEmpty()) ask.setText("O PC está perguntando: \"" + d + "\"\nA confirma, B cancela, ou toque nos botões da janela.");
        ask.setVisibility(d.isEmpty() ? android.view.View.GONE : android.view.View.VISIBLE);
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
        boolean on = prefs.getBoolean(ON, true);
        bar.setVisibility(on ? android.view.View.VISIBLE : android.view.View.GONE);
        if (!on) graph.setVisibility(android.view.View.GONE);
        render();
    }

    /** Choose what the bar shows (from Settings-like panel). */
    void showMenu() {
        GbSheet s = new GbSheet(act, "Barra de desempenho", token == null ? "Para ver GPU, CPU e memória do PC, pareie de novo pelo QR code." : null);
        s.toggle("Mostrar a barra", prefs.getBoolean(ON, true), on -> { prefs.edit().putBoolean(ON, on).apply(); refreshVisibility(); });
        for (int i = 0; i < KEYS.length; i++) {
            final String key = KEYS[i];
            s.toggle(LABELS[i], shown(prefs, key), on -> { prefs.edit().putBoolean(key, on).apply(); refreshVisibility(); });
        }
        s.show();
    }
}

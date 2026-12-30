package com.limelight;

import android.app.Activity;
import android.content.Context;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.File;
import java.nio.charset.StandardCharsets;
import java.text.SimpleDateFormat;
import java.util.Date;
import java.util.Locale;

/**
 * Play history kept on the phone only (files/gb_history.json, newest first, at most 50 sessions).
 * The session in progress is saved every 30 s, so a crash keeps it.
 */
final class GbHistory {
    static final int KEEP = 50;
    private static final Object LOCK = new Object(), FILE = new Object();
    // sample() runs on the video receive thread: file work there made the image stutter every 30 s
    private static final java.util.concurrent.ExecutorService IO = java.util.concurrent.Executors.newSingleThreadExecutor();
    private static JSONObject cur;
    private static GbSessionStats stats;
    private static long startMs, lastSaveMs;
    private static Context app;

    /** Set by a stream that is about to reopen itself: the next begin() of the same game goes on with the same session. */
    static volatile boolean resumeNext;

    /** Starts a session (or goes on with the one being reopened); returns its id for end(). */
    static long begin(Context c, String game, int w, int h, int fps, int kbps, String codec, String network) {
        synchronized (LOCK) {
            boolean resume = resumeNext;
            resumeNext = false;
            if (resume && cur != null && game != null && game.equals(cur.optString("game"))) {
                event("reconexão");
                return cur.optLong("id");
            }
            end(-1);
            try {
                app = c.getApplicationContext();
                startMs = lastSaveMs = System.currentTimeMillis();
                stats = new GbSessionStats();
                cur = new JSONObject().put("id", startMs).put("game", game).put("start", startMs).put("res", w + "x" + h)
                        .put("fps", fps).put("kbps", kbps).put("codec", codec).put("net", network).put("events", new JSONArray());
                save();
                return startMs;
            } catch (Exception e) {
                cur = null;
                return -1;
            }
        }
    }

    /** Once a second. */
    static void sample(float fps, float onePercentLow, int pingMs, float lossPct, int rxKbps) {
        synchronized (LOCK) {
            if (cur == null) return;
            stats.sample(fps, onePercentLow, pingMs, lossPct, rxKbps);
            if (System.currentTimeMillis() - lastSaveMs >= 30_000) save();
        }
    }

    /** "reconexão", "segundo plano", "qualidade 12 Mbps"... */
    static void event(String what) {
        synchronized (LOCK) {
            if (cur == null) return;
            try {
                cur.getJSONArray("events").put(new JSONObject().put("t", (System.currentTimeMillis() - startMs) / 1000).put("what", what));
            } catch (Exception ignored) {
            }
        }
    }

    /** Ends the session with this id (-1: whichever is open); safe to call twice. */
    static void end(long id) {
        synchronized (LOCK) {
            if (cur == null || id != -1 && id != cur.optLong("id")) return;
            save();
            cur = null;
        }
    }

    // Writes the session in progress into the file, replacing its earlier copy (on the IO thread).
    private static void save() {
        try {
            lastSaveMs = System.currentTimeMillis();
            cur.put("secs", (lastSaveMs - startMs) / 1000).put("avgFps", stats.avgFps()).put("avgLow", stats.avgLow())
                    .put("avgPing", stats.avgPing()).put("avgKbps", stats.avgRxKbps()).put("worstLoss", stats.worstLoss);
            final JSONObject snap = new JSONObject(cur.toString());
            final Context c = app;
            IO.execute(() -> {
                synchronized (FILE) {
                    try {
                        JSONArray old = read(c), out = new JSONArray().put(snap);
                        for (int i = 0; i < old.length() && out.length() < KEEP; i++) {
                            if (old.getJSONObject(i).optLong("id") != snap.getLong("id")) out.put(old.get(i));
                        }
                        write(c, out);
                    } catch (Exception e) {
                        LimeLog.warning("PRO2SIR history: " + e);
                    }
                }
            });
        } catch (Exception e) {
            LimeLog.warning("PRO2SIR history: " + e);
        }
    }

    private static File file(Context c) {
        return new File(c.getFilesDir(), "gb_history.json");
    }

    static JSONArray read(Context c) {
        try {
            File f = file(c);
            byte[] b = new byte[(int) f.length()];
            try (java.io.DataInputStream in = new java.io.DataInputStream(new java.io.FileInputStream(f))) {
                in.readFully(b);
            }
            return new JSONArray(new String(b, StandardCharsets.UTF_8));
        } catch (Exception e) {
            return new JSONArray();
        }
    }

    private static void write(Context c, JSONArray a) throws java.io.IOException {
        File f = file(c), tmp = new File(f.getPath() + ".tmp");
        try (java.io.FileOutputStream out = new java.io.FileOutputStream(tmp)) { // java.nio.file needs Android 8
            out.write(a.toString().getBytes(StandardCharsets.UTF_8));
        }
        if (!tmp.renameTo(f)) throw new java.io.IOException("rename");
    }

    private static void remove(Context c, long id) {
        synchronized (FILE) {
            JSONArray old = read(c), out = new JSONArray();
            for (int i = 0; i < old.length(); i++) {
                JSONObject s = old.optJSONObject(i);
                if (s != null && id != -1 && s.optLong("id") != id) out.put(s);
            }
            try {
                write(c, out);
            } catch (java.io.IOException e) {
                LimeLog.warning("PRO2SIR history: " + e);
            }
        }
    }

    private static String num(double v, String unit) {
        return v < 0 ? "sem dados" : String.format(Locale.ROOT, "%.0f", v) + unit;
    }

    private static String duration(long secs) {
        return secs >= 3600 ? secs / 3600 + " h " + secs % 3600 / 60 + " min" : Math.max(1, secs / 60) + " min";
    }

    /** History screen: the latest sessions, each opens its details. */
    static void show(Activity a) {
        JSONArray all = read(a);
        if (all.length() == 0) {
            new GbSheet(a, "Histórico de jogo", null).note("Nenhuma sessão ainda. Cada jogo que você abrir aparece aqui, só neste celular.")
                    .action("Voltar", null, null).icon(R.drawable.gb_i_back).show();
            return;
        }
        long total = 0;
        for (int i = 0; i < all.length(); i++) total += all.optJSONObject(i).optLong("secs");
        GbSheet s = new GbSheet(a, "Histórico de jogo", all.length() + " sessões · " + duration(total) + " jogando");
        SimpleDateFormat day = new SimpleDateFormat("dd/MM HH:mm", Locale.forLanguageTag("pt-BR"));
        for (int i = 0; i < Math.min(all.length(), 11); i++) {
            JSONObject e = all.optJSONObject(i);
            s.sub(e.optString("game"), day.format(new Date(e.optLong("start"))) + " · " + duration(e.optLong("secs")), () -> detail(a, e)).icon(R.drawable.gb_i_list);
        }
        s.danger("Apagar tudo", () -> GbSheet.confirm(a, "Apagar o histórico?", "Todas as sessões guardadas neste celular somem.", "Apagar tudo",
                () -> remove(a, -1))).icon(R.drawable.gb_i_close);
        s.show();
    }

    private static void detail(Activity a, JSONObject e) {
        StringBuilder ev = new StringBuilder();
        JSONArray evs = e.optJSONArray("events");
        for (int i = 0; evs != null && i < evs.length(); i++) {
            JSONObject x = evs.optJSONObject(i);
            ev.append("\n").append(duration(x.optLong("t"))).append(": ").append(x.optString("what"));
        }
        GbSheet s = new GbSheet(a, e.optString("game"), duration(e.optLong("secs")) + " · " + e.optString("res") + " · " + e.optInt("fps") + " FPS · "
                + e.optString("net"));
        s.note("FPS médio: " + num(e.optDouble("avgFps", -1), "") + "    1% low: " + num(e.optDouble("avgLow", -1), "")
                + "\nPing médio: " + num(e.optDouble("avgPing", -1), " ms") + "    Pior perda: "
                + (e.optDouble("worstLoss", -1) < 0 ? "sem dados" : String.format(Locale.ROOT, "%.1f%%", e.optDouble("worstLoss")))
                + "\nDados recebidos: " + num(e.optDouble("avgKbps", -1) / 1000, " Mbps (média)") + "    Taxa pedida: " + e.optInt("kbps") / 1000 + " Mbps"
                + (ev.length() > 0 ? "\n" + ev : ""));
        s.action("Voltar", null, null).icon(R.drawable.gb_i_back);
        s.danger("Apagar esta sessão", () -> remove(a, e.optLong("id"))).icon(R.drawable.gb_i_close);
        s.show();
    }
}

package com.limelight;

import android.app.Activity;
import android.content.SharedPreferences;
import android.preference.PreferenceManager;

import com.limelight.preferences.PreferenceConfiguration;

/**
 * A game's own stream settings (resolution, FPS, quality) on top of the general ones. Empty = use the general setting.
 * Kept per PC and game name in the default preferences as "res;fps;quality".
 */
final class GbProfiles {
    static final String[] RES = {"", "1280x720", "1920x1080"}, RES_LABEL = {"Igual às configurações", "720p", "1080p"};
    static final String[] FPS = {"", "30", "60", "90", "120"}, FPS_LABEL = {"Igual às configurações", "30 FPS", "60 FPS", "90 FPS", "120 FPS"};
    static final String[] Q = {"", "auto", "high", "medium", "low"}, Q_LABEL = {"Igual às configurações", "Automática", "Alta", "Média", "Leve"};

    private static String key(String pcUuid, String game) {
        return "gb_prof_" + pcUuid + "|" + game;
    }

    /** {res, fps, quality}, each "" when the game uses the general setting. */
    static String[] parse(String stored) {
        String[] p = (stored == null ? "" : stored).split(";", -1);
        return new String[]{p.length > 0 ? p[0] : "", p.length > 1 ? p[1] : "", p.length > 2 ? p[2] : ""};
    }

    static String[] get(SharedPreferences p, String pcUuid, String game) {
        return parse(p.getString(key(pcUuid, game), null));
    }

    static boolean has(SharedPreferences p, String pcUuid, String game) {
        String[] v = get(p, pcUuid, game);
        return !(v[0] + v[1] + v[2]).isEmpty();
    }

    /** The resolution and FPS the stream uses: the profile's where it has one, else the general setting. */
    static String[] video(String[] prof, String generalRes, String generalFps) {
        return new String[]{prof[0].isEmpty() ? generalRes : prof[0], prof[1].isEmpty() ? generalFps : prof[1]};
    }

    /** The quality to use for this game. */
    static String quality(SharedPreferences p, String pcUuid, String game, String general) {
        String q = get(p, pcUuid, game)[2];
        return q.isEmpty() ? general : q;
    }

    /** Puts the game's profile over the general settings; no profile = changes nothing. */
    static void apply(SharedPreferences p, String pcUuid, String game, PreferenceConfiguration c) {
        String[] prof = get(p, pcUuid, game);
        if (prof[0].isEmpty() && prof[1].isEmpty()) return;
        String[] v = video(prof, p.getString("list_resolution", "1920x1080"), p.getString("list_fps", "120"));
        String[] wh = v[0].split("x");
        c.width = Integer.parseInt(wh[0]);
        c.height = Integer.parseInt(wh[1]);
        c.fps = Integer.parseInt(v[1]);
        c.bitrate = PreferenceConfiguration.getDefaultBitrate(v[0], v[1]); // as Configurações does when these change
    }

    /** Sets one field (0 resolution, 1 FPS, 2 quality) of the game's profile; "" = use the general setting. */
    static void set(SharedPreferences p, String pcUuid, String game, int field, String value) {
        String[] prof = get(p, pcUuid, game);
        prof[field] = value;
        put(p, pcUuid, game, prof);
    }

    private static void put(SharedPreferences p, String pcUuid, String game, String[] prof) {
        String v = prof[0] + ";" + prof[1] + ";" + prof[2];
        if (v.equals(";;")) p.edit().remove(key(pcUuid, game)).apply();
        else p.edit().putString(key(pcUuid, game), v).apply();
    }

    private static String label(String[] values, String[] labels, String v) {
        int i = java.util.Arrays.asList(values).indexOf(v);
        return i <= 0 ? "Geral" : labels[i];
    }

    /** Menu to change the game's profile; changed runs after each change. */
    static void edit(Activity a, String pcUuid, String game, Runnable changed) {
        SharedPreferences p = PreferenceManager.getDefaultSharedPreferences(a);
        String[] prof = get(p, pcUuid, game);
        GbSheet s = new GbSheet(a, "Perfil de " + game, "Vale só para este jogo. \"Geral\" usa as Configurações.");
        String[][] values = {RES, FPS, Q}, labels = {RES_LABEL, FPS_LABEL, Q_LABEL};
        String[] titles = {"Resolução", "FPS", "Qualidade"};
        int[] icons = {R.drawable.gb_i_image, R.drawable.gb_i_speed, R.drawable.gb_i_signal};
        for (int f = 0; f < 3; f++) {
            final int field = f;
            s.sub(titles[f], label(values[f], labels[f], prof[f]), () -> GbSheet.choose(a, titles[field], "Para " + game, labels[field],
                    Math.max(0, java.util.Arrays.asList(values[field]).indexOf(prof[field])), i -> {
                        prof[field] = values[field][i];
                        put(p, pcUuid, game, prof);
                        if (changed != null) changed.run();
                        edit(a, pcUuid, game, changed); // a pick closes the menus: back with the new value, to change the next one
                    })).icon(icons[f]);
        }
        s.action("Pronto", null, null).icon(R.drawable.gb_i_back);
        if (has(p, pcUuid, game)) s.danger("Apagar o perfil", () -> {
            put(p, pcUuid, game, new String[]{"", "", ""});
            if (changed != null) changed.run();
        }).icon(R.drawable.gb_i_close);
        s.show();
    }
}

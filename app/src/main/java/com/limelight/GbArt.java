package com.limelight;

import android.content.ContentResolver;
import android.content.ContentUris;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.net.Uri;
import android.os.Build;
import android.provider.MediaStore;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.os.Handler;
import android.os.Looper;
import android.util.LruCache;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.net.URLEncoder;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Background art and logo for a game, looked up by name in the public Steam store (no key, no PC port).
 * Results are cached on disk; games the store doesn't know (e.g. Switch titles) simply get none.
 */
final class GbArt {
    interface Callback {
        void onArt(String name, Bitmap hero, Bitmap logo);
    }

    private static final ExecutorService POOL = Executors.newSingleThreadExecutor();
    // hero and logo of the last games seen; a hero takes about 5 MB, so older ones are read from disk again
    private static final LruCache<String, Bitmap[]> MEMORY = new LruCache<>(12);
    private static final String ASSETS = "https://shared.akamai.steamstatic.com/store_item_assets/";

    static void load(final Context ctx, final String name, final Callback cb) {
        final String key = norm(name);
        Bitmap[] m = MEMORY.get(key);
        if (m != null) {
            cb.onArt(name, m[0], m[1]);
            return;
        }
        final File dir = new File(ctx.getCacheDir(), "gbart2") /* v2: retry art missed before hashed paths */;
        final Handler main = new Handler(Looper.getMainLooper());
        POOL.execute(() -> {
            Bitmap[] art = MEMORY.get(key); // asked for again while the first request was still loading
            if (art == null) {
                art = new Bitmap[2];
                try {
                    if (!restoreTried) {
                        restoreTried = true;
                        restore(ctx);
                    }
                    dir.mkdirs();
                    File heroF = new File(dir, key + "_hero.jpg"), logoF = new File(dir, key + "_logo.png"), none = new File(dir, key + ".none");
                    if (!heroF.exists() && !none.exists()) {
                        try {
                            fetch(name, heroF, logoF);
                            if (!heroF.exists()) {
                                new FileOutputStream(none).close(); // not in the store: don't ask again
                            }
                        } catch (Exception ignored) { // no internet: the user's own images below still show
                        }
                    }
                    File own = custom(ctx, name, false), ownLogo = custom(ctx, name, true);
                    art[0] = own.exists() ? decode(own, 1600) : decode(heroF, 1280);
                    art[1] = ownLogo.exists() ? decode(ownLogo, 640) : decode(logoF, 640);
                } catch (Exception ignored) {
                }
                MEMORY.put(key, art);
            }
            final Bitmap hero = art[0], logo = art[1];
            main.post(() -> cb.onArt(name, hero, logo));
        });
    }

    // A background or logo chosen by the user wins over the store art.
    static boolean hasCustom(Context ctx, String name, boolean logo) {
        return custom(ctx, name, logo).exists();
    }

    static void setCustom(Context ctx, String name, InputStream in, boolean logo) throws Exception {
        restore(ctx); // the picker has the photo permission now: bring back copies from before a reinstall first
        File f = custom(ctx, name, logo);
        f.getParentFile().mkdirs();
        try (InputStream i = in; FileOutputStream out = new FileOutputStream(f)) {
            byte[] buf = new byte[16384];
            int n, total = 0;
            while ((n = i.read(buf)) > 0) {
                out.write(buf, 0, n);
                if ((total += n) > 30 * 1024 * 1024) {
                    throw new Exception("too big");
                }
            }
        }
        if (decode(f, 64) == null) {
            f.delete();
            throw new Exception("not an image");
        }
        auto(f).delete();
        backup(ctx, f);
        MEMORY.evictAll();
    }

    private static File auto(File f) {
        return new File(f.getPath() + ".auto");
    }

    /**
     * Makes this phone and the PC have the same chosen backgrounds and logos: for each one the newest choice wins, going
     * back to the automatic one included. Runs in the background; changed is called when something new came from the PC.
     */
    static void sync(final Context ctx, final String base, final String token, final java.util.List<String> names, final Runnable changed) {
        POOL.execute(() -> {
            boolean news = false;
            try {
                if (!restoreTried) {
                    restoreTried = true;
                    restore(ctx);
                }
                JSONObject pc = new JSONObject(new String(call(base, token, "GET", "/art/list", null), "UTF-8"));
                for (String name : names) {
                    JSONObject its = pc.optJSONObject(name);
                    for (int i = 0; i < 2; i++) {
                        boolean logo = i == 1;
                        File f = custom(ctx, name, logo);
                        String uri = "/art?kind=" + (logo ? "logo" : "hero") + "&name=" + URLEncoder.encode(name, "UTF-8");
                        long there = its == null ? 0 : its.optLong(logo ? "logo" : "hero"), here = f.exists() ? f.lastModified() : auto(f).lastModified(); // there < 0: back to the automatic one
                        if (Math.abs(Math.abs(there) - here) < 2000) continue; // some phones keep whole seconds
                        if (here > Math.abs(there)) {
                            call(base, token, "POST", uri + "&at=" + here, f.exists() ? small(f, logo) : new byte[0]);
                            continue;
                        }
                        f.getParentFile().mkdirs();
                        if (there > 0) {
                            byte[] b = call(base, token, "GET", uri, null);
                            try (FileOutputStream o = new FileOutputStream(f)) {
                                o.write(b);
                            }
                            auto(f).delete();
                            f.setLastModified(there);
                        } else {
                            f.delete();
                            new FileOutputStream(auto(f)).close();
                            auto(f).setLastModified(-there);
                        }
                        news = true;
                    }
                }
            } catch (Exception ignored) { // the PC is off, away or not updated yet: next time
            }
            if (news) {
                MEMORY.evictAll();
                new Handler(Looper.getMainLooper()).post(changed);
            }
        });
    }

    private static byte[] small(File f, boolean logo) {
        int w = logo ? 800 : 1920;
        Bitmap b = decode(f, w);
        if (b.getWidth() > w) b = Bitmap.createScaledBitmap(b, w, Math.max(1, b.getHeight() * w / b.getWidth()), true);
        ByteArrayOutputStream o = new ByteArrayOutputStream();
        b.compress(logo ? Bitmap.CompressFormat.PNG : Bitmap.CompressFormat.JPEG, 90, o);
        return o.toByteArray();
    }

    // see artHandler in host/art.go
    private static byte[] call(String base, String token, String method, String uri, byte[] body) throws Exception {
        StringBuilder sum = new StringBuilder();
        for (byte b : java.security.MessageDigest.getInstance("SHA-256").digest(body == null ? new byte[0] : body)) sum.append(String.format("%02x", b));
        HttpURLConnection c = (HttpURLConnection) new URL(base + uri).openConnection();
        c.setConnectTimeout(3000);
        c.setReadTimeout(20000);
        c.setRequestMethod(method);
        c.setRequestProperty("X-GB-Sign", GbHud.sign(token, method + " " + uri + " " + sum));
        try {
            if (body != null) {
                c.setDoOutput(true);
                c.setFixedLengthStreamingMode(body.length);
                c.getOutputStream().write(body);
            }
            if (c.getResponseCode() != 200) throw new Exception("HTTP " + c.getResponseCode());
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            try (InputStream in = c.getInputStream()) {
                copy(in, out);
            }
            return out.toByteArray();
        } finally {
            c.disconnect();
        }
    }

    static void clearCustom(Context ctx, String name, boolean logo) {
        File f = custom(ctx, name, logo);
        f.delete();
        try {
            f.getParentFile().mkdirs();
            new FileOutputStream(auto(f)).close(); // the PC has to know since when
        } catch (Exception ignored) {
        }
        unbackup(ctx, f.getName());
        MEMORY.remove(norm(name));
    }

    // App data is wiped when the app is uninstalled, so every custom image also gets a copy in the
    // phone's Pictures/PRO2SIR folder; a fresh install copies them back (needs the photo permission).
    private static final String BACKUP = "Pictures/PRO2SIR/", PREFIX = "pro2sir_";
    private static volatile boolean restoreTried;

    private static void backup(Context ctx, File f) {
        if (Build.VERSION.SDK_INT < 29) return;
        try {
            unbackup(ctx, f.getName());
            ContentValues v = new ContentValues();
            v.put(MediaStore.MediaColumns.DISPLAY_NAME, PREFIX + f.getName());
            v.put(MediaStore.MediaColumns.MIME_TYPE, isPng(f) ? "image/png" : "image/jpeg");
            v.put(MediaStore.MediaColumns.RELATIVE_PATH, BACKUP);
            ContentResolver cr = ctx.getContentResolver();
            Uri u = cr.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, v);
            if (u == null) return;
            try (InputStream i = new FileInputStream(f); OutputStream o = cr.openOutputStream(u)) {
                copy(i, o);
            }
        } catch (Exception ignored) {
        }
    }

    // shortcut: a copy made by an earlier install can't be deleted without asking; a newer copy wins on restore anyway
    private static void unbackup(Context ctx, String file) {
        if (Build.VERSION.SDK_INT < 29) return;
        try {
            ctx.getContentResolver().delete(MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                    MediaStore.MediaColumns.RELATIVE_PATH + "=? AND " + MediaStore.MediaColumns.DISPLAY_NAME + " LIKE ?",
                    new String[]{BACKUP, PREFIX + file + "%"});
        } catch (Exception ignored) {
        }
    }

    private static void restore(Context ctx) {
        File dir = new File(ctx.getFilesDir(), "gbart");
        if (dir.exists() || Build.VERSION.SDK_INT < 29) return;
        ContentResolver cr = ctx.getContentResolver();
        try (Cursor c = cr.query(MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                new String[]{MediaStore.MediaColumns._ID, MediaStore.MediaColumns.DISPLAY_NAME},
                MediaStore.MediaColumns.RELATIVE_PATH + "=?", new String[]{BACKUP},
                MediaStore.MediaColumns.DATE_ADDED + " ASC")) { // oldest first: the newest copy of a name wins
            while (c != null && c.moveToNext()) {
                String n = backupName(c.getString(1));
                if (n == null) continue;
                dir.mkdirs();
                Uri u = ContentUris.withAppendedId(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, c.getLong(0));
                try (InputStream i = cr.openInputStream(u); OutputStream o = new FileOutputStream(new File(dir, n))) {
                    copy(i, o);
                } catch (Exception ignored) {
                }
                new File(dir, n).setLastModified(10_000); // an old choice: what the PC has comes first
            }
        } catch (Exception ignored) {
        }
    }

    /** "pro2sir_eldenring_logo_custom (1).png" -> "eldenring_logo_custom"; null for anything else. */
    static String backupName(String display) {
        if (display == null || !display.startsWith(PREFIX)) return null;
        String n = display.substring(PREFIX.length()).replaceAll("( \\(\\d+\\))?(\\.[A-Za-z]+)?$", "");
        return n.matches("[a-z0-9]+_(logo_)?custom") ? n : null;
    }

    private static boolean isPng(File f) {
        try (InputStream i = new FileInputStream(f)) {
            return i.read() == 0x89 && i.read() == 'P';
        } catch (Exception e) {
            return false;
        }
    }

    private static void copy(InputStream i, OutputStream o) throws Exception {
        byte[] buf = new byte[16384];
        int n;
        while ((n = i.read(buf)) > 0) o.write(buf, 0, n);
    }

    private static File custom(Context ctx, String name, boolean logo) {
        return new File(new File(ctx.getFilesDir(), "gbart"), norm(name) + (logo ? "_logo_custom" : "_custom"));
    }

    private static void fetch(String name, File heroOut, File logoOut) throws Exception {
        JSONArray items = new JSONObject(get("https://store.steampowered.com/api/storesearch/?l=english&cc=US&term="
                + URLEncoder.encode(name, "UTF-8"))).optJSONArray("items");
        if (items == null) {
            return;
        }
        String want = norm(name), id = null;
        for (int pass = 0; pass < 2 && id == null; pass++) { // exact name first, then "name + suffix"
            for (int i = 0; i < items.length(); i++) {
                String n = norm(items.getJSONObject(i).optString("name"));
                if (n.isEmpty()) {
                    continue;
                }
                if (pass == 0 ? n.equals(want) : (n.startsWith(want) || want.startsWith(n))) {
                    id = String.valueOf(items.getJSONObject(i).getInt("id"));
                    break;
                }
            }
        }
        if (id == null) {
            return;
        }
        String fmt = null, heroFile = null;
        try {
            String q = "{\"ids\":[{\"appid\":" + id + "}],\"context\":{\"language\":\"english\",\"country_code\":\"US\"},\"data_request\":{\"include_assets\":true}}";
            JSONObject assets = new JSONObject(get("https://api.steampowered.com/IStoreBrowseService/GetItems/v1/?input_json="
                    + URLEncoder.encode(q, "UTF-8"))).getJSONObject("response").getJSONArray("store_items").getJSONObject(0).getJSONObject("assets");
            fmt = assets.optString("asset_url_format", null);
            heroFile = assets.optString("library_hero", null);
        } catch (Exception ignored) {
        }
        // Newer games keep library art under a hash folder ("<hash>/logo.png"), which the store API
        // doesn't list for the logo; the public PICS mirror at steamcmd.net has the exact paths.
        String picsHero = null, picsLogo = null;
        try {
            JSONObject full = new JSONObject(get("https://api.steamcmd.net/v1/info/" + id)).getJSONObject("data")
                    .getJSONObject(id).getJSONObject("common").getJSONObject("library_assets_full");
            picsHero = full.getJSONObject("library_hero").getJSONObject("image").optString("english", null);
            picsLogo = full.getJSONObject("library_logo").getJSONObject("image").optString("english", null);
        } catch (Exception ignored) {
        }
        String base = ASSETS + "steam/apps/" + id + "/";
        String[] heroUrls = {
                picsHero != null ? base + picsHero : null,
                fmt != null && heroFile != null ? ASSETS + fmt.replace("${FILENAME}", heroFile) : null,
                ASSETS + "steam/apps/" + id + "/library_hero.jpg",
        };
        String[] logoUrls = {
                picsLogo != null ? base + picsLogo : null,
                fmt != null ? ASSETS + fmt.replace("${FILENAME}", "logo.png") : null,
                ASSETS + "steam/apps/" + id + "/logo.png",
        };
        save(heroUrls, heroOut);
        save(logoUrls, logoOut);
    }

    private static void save(String[] urls, File out) {
        for (String u : urls) {
            if (u == null) {
                continue;
            }
            try {
                byte[] b = getBytes(u);
                if (BitmapFactory.decodeByteArray(b, 0, b.length) != null) {
                    FileOutputStream f = new FileOutputStream(out);
                    f.write(b);
                    f.close();
                    return;
                }
            } catch (Exception ignored) {
            }
        }
    }

    private static Bitmap decode(File f, int maxW) {
        if (!f.exists()) {
            return null;
        }
        BitmapFactory.Options o = new BitmapFactory.Options();
        o.inJustDecodeBounds = true;
        BitmapFactory.decodeFile(f.getPath(), o);
        o.inSampleSize = 1;
        while (o.outWidth / (o.inSampleSize * 2) >= maxW) {
            o.inSampleSize *= 2;
        }
        o.inJustDecodeBounds = false;
        return BitmapFactory.decodeFile(f.getPath(), o);
    }

    static String norm(String s) {
        return s.toLowerCase(Locale.ROOT).replaceAll("[^a-z0-9]", "");
    }

    private static String get(String url) throws Exception {
        return new String(getBytes(url), "UTF-8");
    }

    private static byte[] getBytes(String url) throws Exception {
        HttpURLConnection c = (HttpURLConnection) new URL(url).openConnection();
        c.setConnectTimeout(6000);
        c.setReadTimeout(10000);
        try {
            if (c.getResponseCode() != 200) {
                throw new Exception("HTTP " + c.getResponseCode());
            }
            InputStream in = c.getInputStream();
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            byte[] buf = new byte[16384];
            int n;
            while ((n = in.read(buf)) > 0) {
                out.write(buf, 0, n);
                if (out.size() > 12 * 1024 * 1024) {
                    throw new Exception("too big");
                }
            }
            return out.toByteArray();
        } finally {
            c.disconnect();
        }
    }
}

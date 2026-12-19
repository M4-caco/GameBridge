package com.limelight;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.widget.Toast;

import androidx.core.content.FileProvider;

import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.Scanner;

/**
 * In-app update: CI publishes each build to the "latest" GitHub release with version.txt (build number);
 * versionCode is 1000 + build. When a newer build exists we offer it, download the APK and hand it to
 * Android's installer (Android always asks the user to confirm an install).
 */
final class GbUpdater {
    private static final String BASE = "https://github.com/M4-caco/GameBridge/releases/download/latest/";
    private static long lastCheck;  // checks at most every 30 minutes (on every screen resume)
    private static int pending;     // newer build found but not offered yet
    private static boolean offered; // the offer is shown once per app run (unless asked from Settings)
    // The PC screen often hands over to the games screen right away: the offer goes to the latest screen.
    private static java.lang.ref.WeakReference<Activity> target;

    static int currentBuild() {
        return BuildConfig.VERSION_CODE - 1000; // local builds (versionCode 315) are <= 0 and never update
    }

    /** Automatic check, called when a screen resumes. */
    static void check(Activity a) {
        target = new java.lang.ref.WeakReference<>(a);
        if (currentBuild() <= 0) return;
        if (pending > 0 && !offered) {
            offer(a, pending);
            return;
        }
        if (System.currentTimeMillis() - lastCheck < 30 * 60 * 1000) return;
        lastCheck = System.currentTimeMillis();
        fetch(a, false);
    }

    /** "Procurar atualização" in Settings: always asks GitHub and always answers. */
    static void checkNow(Activity a) {
        target = new java.lang.ref.WeakReference<>(a);
        if (currentBuild() <= 0) {
            Toast.makeText(a, "Versão de desenvolvimento: não se atualiza sozinha", Toast.LENGTH_LONG).show();
            return;
        }
        Toast.makeText(a, "Procurando…", Toast.LENGTH_SHORT).show();
        fetch(a, true);
    }

    private static void fetch(Activity a, boolean manual) {
        int cur = currentBuild();
        new Thread(() -> {
            int latest = -1;
            try (Scanner s = new Scanner(open(BASE + "version.txt").getInputStream())) {
                latest = Integer.parseInt(s.next().trim());
            } catch (Exception e) {
                LimeLog.warning("PRO2SIR update check: " + e);
            }
            final int l = latest;
            new Handler(Looper.getMainLooper()).post(() -> {
                Activity t = target.get();
                if (l > cur) {
                    pending = l;
                    if (manual || !offered) offer(t, l);
                } else if (manual && t != null) {
                    Toast.makeText(t, l < 0 ? "Sem conexão com o servidor de atualização" : "Você já está na versão mais nova (build " + cur + ")", Toast.LENGTH_LONG).show();
                }
            });
        }).start();
    }

    private static void offer(Activity a, int build) {
        if (a == null || a.isFinishing() || a.isDestroyed()) return; // stays pending for the next screen
        offered = true;
        new AlertDialog.Builder(a)
                .setTitle("Nova versão do PRO2SIR")
                .setMessage("Tem uma versão nova do app (build " + build + "; você está na " + currentBuild() + "). Atualizar agora? Leva menos de um minuto.")
                .setPositiveButton("Atualizar", (d, w) -> download(a))
                .setNegativeButton("Depois", null)
                .show();
    }

    private static void download(Activity a) {
        Toast.makeText(a, "Baixando a atualização…", Toast.LENGTH_LONG).show();
        new Thread(() -> {
            try {
                File dir = new File(a.getCacheDir(), "update");
                dir.mkdirs();
                File apk = new File(dir, "PRO2SIR.apk");
                try (InputStream in = open(BASE + "PRO2SIR.apk").getInputStream(); OutputStream out = new FileOutputStream(apk)) {
                    byte[] buf = new byte[64 * 1024];
                    for (int n; (n = in.read(buf)) > 0; ) out.write(buf, 0, n);
                }
                Uri uri = FileProvider.getUriForFile(a, a.getPackageName() + ".gbupdate", apk);
                Intent i = new Intent(Intent.ACTION_VIEW).setDataAndType(uri, "application/vnd.android.package-archive")
                        .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
                a.runOnUiThread(() -> a.startActivity(i));
            } catch (Exception e) {
                a.runOnUiThread(() -> Toast.makeText(a, "Não consegui baixar a atualização: " + e.getMessage(), Toast.LENGTH_LONG).show());
            }
        }).start();
    }

    private static HttpURLConnection open(String url) throws Exception {
        HttpURLConnection c = (HttpURLConnection) new URL(url).openConnection();
        c.setConnectTimeout(15000);
        c.setReadTimeout(60000);
        c.setInstanceFollowRedirects(true); // github.com -> its download host (both https)
        if (c.getResponseCode() != 200) throw new Exception("HTTP " + c.getResponseCode());
        return c;
    }
}

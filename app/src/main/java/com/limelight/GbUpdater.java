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
    private static boolean checked; // once per app run
    // The PC screen often hands over to the games screen right away: the offer goes to the latest screen.
    private static java.lang.ref.WeakReference<Activity> target;

    static void check(Activity a) {
        target = new java.lang.ref.WeakReference<>(a);
        int cur = BuildConfig.VERSION_CODE - 1000;
        if (checked || cur <= 0) return; // local builds (versionCode 315) never update
        checked = true;
        new Thread(() -> {
            try {
                int latest;
                try (Scanner s = new Scanner(open(BASE + "version.txt").getInputStream())) {
                    latest = Integer.parseInt(s.next().trim());
                }
                if (latest > cur) {
                    new Handler(Looper.getMainLooper()).post(() -> offer(target.get(), latest));
                }
            } catch (Exception e) {
                LimeLog.warning("PRO2SIR update check: " + e);
            }
        }).start();
    }

    private static void offer(Activity a, int build) {
        if (a == null || a.isFinishing()) return;
        new AlertDialog.Builder(a)
                .setTitle("Nova versão do PRO2SIR")
                .setMessage("Tem uma versão nova do app (build " + build + "). Atualizar agora? Leva menos de um minuto.")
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

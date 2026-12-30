package com.limelight;

import android.app.Activity;
import android.content.Intent;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.widget.TextView;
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
    private static File waitingApk; // downloaded, waiting for the "install unknown apps" permission

    static int currentBuild() {
        return BuildConfig.VERSION_CODE - 1000; // local builds (versionCode 315) are <= 0 and never update
    }

    /** Automatic check, called when a screen resumes. */
    static void check(Activity a) {
        target = new java.lang.ref.WeakReference<>(a);
        if (currentBuild() <= 0) return;
        if (waitingApk != null && canInstall(a)) { // back from the permission screen
            File apk = waitingApk;
            waitingApk = null;
            install(a, apk);
            return;
        }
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
        GbSheet s = new GbSheet(a, "Nova versão do PRO2SIR", "Build " + build + " disponível (você está na " + currentBuild() + "). Leva menos de um minuto.");
        s.action("Atualizar agora", null, () -> download(a));
        s.action("Depois", null, null);
        s.show();
    }

    // Shows the progress (15 MB can take a while on mobile data) and checks the file is complete before installing.
    private static void download(Activity a) {
        final boolean[] cancelled = {false};
        GbSheet s = new GbSheet(a, "Atualizando o PRO2SIR", "Baixando a nova versão. Pode continuar usando o celular.");
        TextView st = s.status("Conectando…");
        s.action("Cancelar", null, () -> cancelled[0] = true);
        s.show();
        new Thread(() -> {
            File apk = new File(new File(a.getCacheDir(), "update"), "PRO2SIR.apk");
            try {
                apk.getParentFile().mkdirs();
                HttpURLConnection c = open(BASE + "PRO2SIR.apk");
                long total = c.getContentLength(), got = 0, shown = 0; // getContentLengthLong needs Android 7
                try (InputStream in = c.getInputStream(); OutputStream out = new FileOutputStream(apk)) {
                    byte[] buf = new byte[64 * 1024];
                    for (int n; (n = in.read(buf)) > 0; ) {
                        if (cancelled[0]) return;
                        out.write(buf, 0, n);
                        got += n;
                        if (got - shown > 256 * 1024 || got == total) {
                            shown = got;
                            final String txt = total > 0 ? (got * 100 / total) + "%  ·  " + (got >> 20) + " de " + (total >> 20) + " MB" : (got >> 20) + " MB";
                            a.runOnUiThread(() -> st.setText(txt));
                        }
                    }
                }
                if (total > 0 && got != total) throw new Exception("download incompleto (" + got + " de " + total + " bytes)");
                a.runOnUiThread(() -> {
                    s.dismiss();
                    install(a, apk);
                });
            } catch (Exception e) {
                apk.delete();
                if (cancelled[0]) return;
                a.runOnUiThread(() -> {
                    s.dismiss();
                    GbSheet f = new GbSheet(a, "Não consegui baixar", "Verifique a internet e tente de novo em Configurações → Sobre → Procurar atualização.");
                    f.note(String.valueOf(e.getMessage()));
                    f.action("Ok", null, null);
                    f.show();
                });
            }
        }).start();
    }

    private static boolean canInstall(Activity a) {
        return android.os.Build.VERSION.SDK_INT < 26 || a.getPackageManager().canRequestPackageInstalls();
    }

    // Android only lets an app open its installer after you allow "install unknown apps" for it, once.
    private static void install(Activity a, File apk) {
        if (!canInstall(a)) {
            waitingApk = apk;
            GbSheet p = new GbSheet(a, "Falta uma permissão", "O Android precisa deixar o PRO2SIR instalar as próprias atualizações (só uma vez).");
            p.note("Na próxima tela, ligue \u201cPermitir desta fonte\u201d (ou \u201cPermitir instalar apps\u201d) e volte para o PRO2SIR. A instalação continua sozinha.");
            p.action("Abrir permissão", null, () -> a.startActivity(new Intent(android.provider.Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                    Uri.parse("package:" + a.getPackageName()))));
            p.action("Agora não", null, null);
            p.show();
            return;
        }
        try {
            Uri uri = FileProvider.getUriForFile(a, a.getPackageName() + ".gbupdate", apk);
            Intent i = new Intent(Intent.ACTION_VIEW).setDataAndType(uri, "application/vnd.android.package-archive")
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_ACTIVITY_NEW_TASK);
            a.startActivity(i);
        } catch (Exception e) {
            Toast.makeText(a, "O Android não abriu o instalador: " + e.getMessage(), Toast.LENGTH_LONG).show();
        }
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

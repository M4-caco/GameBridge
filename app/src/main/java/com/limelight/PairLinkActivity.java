package com.limelight;

import android.app.Activity;
import android.content.ComponentName;
import android.content.Intent;
import android.content.ServiceConnection;
import android.net.Uri;
import android.os.Bundle;
import android.os.IBinder;
import android.widget.Toast;

import com.limelight.binding.PlatformBinding;
import com.limelight.computers.ComputerManagerService;
import com.limelight.nvstream.http.ComputerDetails;
import com.limelight.nvstream.http.NvHTTP;
import com.limelight.nvstream.http.PairingManager;
import com.limelight.nvstream.http.PairingManager.PairState;
import com.limelight.utils.Dialog;
import com.limelight.utils.ServerHelper;
import com.limelight.utils.SpinnerDialog;

import java.net.InetAddress;

/**
 * GameBridge: handles gamebridge://pair?host=192.168.0.10&port=47989&pin=1234
 * (the QR code shown by GameBridge Host). Scanning it with the phone camera adds the PC
 * and pairs with the PIN in the link, so nothing has to be typed on either side.
 */
public class PairLinkActivity extends Activity {
    private String host, pin, mtok, mport;
    private int port;
    private SpinnerDialog spinner;
    private ComputerManagerService.ComputerManagerBinder binder;
    private boolean bound;

    private final ServiceConnection conn = new ServiceConnection() {
        public void onServiceConnected(ComponentName name, IBinder b) {
            binder = (ComputerManagerService.ComputerManagerBinder) b;
            new Thread(PairLinkActivity.this::pairNow).start();
        }

        public void onServiceDisconnected(ComponentName name) {
            binder = null;
        }
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        Uri u = getIntent().getData();
        try {
            host = u.getQueryParameter("host");
            pin = u.getQueryParameter("pin");
            mtok = u.getQueryParameter("mtok");
            mport = u.getQueryParameter("mport");
            String p = u.getQueryParameter("port");
            port = p == null ? NvHTTP.DEFAULT_HTTP_PORT : Integer.parseInt(p);
        } catch (Exception e) {
            host = null;
        }
        if (host == null || host.isEmpty() || pin == null || !pin.matches("\\d{4}") || port < 1 || port > 65535) {
            Toast.makeText(this, "QR code inválido", Toast.LENGTH_LONG).show();
            finish();
            return;
        }
        spinner = SpinnerDialog.displayDialog(this, "PRO2SIR", "Conectando ao PC " + host + "…", false);
        bound = bindService(new Intent(this, ComputerManagerService.class), conn, BIND_AUTO_CREATE);
    }

    private void pairNow() {
        String error = null;
        ComputerDetails pc = null;
        try {
            // Only pair with machines on the local network; a link pointing elsewhere is refused.
            InetAddress addr = InetAddress.getByName(host);
            if (!(addr.isSiteLocalAddress() || addr.isLinkLocalAddress() || addr.isLoopbackAddress())) {
                throw new SecurityException("o endereço " + host + " não é da rede local");
            }
            ComputerDetails details = new ComputerDetails();
            details.manualAddress = new ComputerDetails.AddressTuple(host, port);
            if (!binder.addComputerBlocking(details)) {
                throw new Exception("Não consegui alcançar o PC em " + host + ". " + getString(R.string.addpc_fail));
            }
            pc = binder.getComputer(details.uuid);
            if (pc == null) {
                pc = details;
            }
            NvHTTP http = new NvHTTP(ServerHelper.getCurrentAddressFromComputer(pc), pc.httpsPort,
                    binder.getUniqueId(), pc.serverCert, PlatformBinding.getCryptoProvider(this));
            if (http.getPairState() != PairState.PAIRED) {
                PairingManager pm = http.getPairingManager();
                PairState st = pm.pair(http.getServerInfo(true), pin);
                if (st == PairState.PIN_WRONG) {
                    throw new Exception("O PC não aprovou o PIN. O QR code expirou ou já foi usado: gere outro no PC.");
                } else if (st == PairState.ALREADY_IN_PROGRESS) {
                    throw new Exception("Já existe um pareamento em andamento no PC. Espere um minuto e gere outro QR code.");
                } else if (st != PairState.PAIRED) {
                    throw new Exception(pc.runningGameId != 0 ? getString(R.string.pair_pc_ingame) : getString(R.string.pair_fail));
                }
                pc.serverCert = pm.getPairedCert();
                binder.invalidateStateForComputer(pc.uuid);
            }
        } catch (Exception e) {
            error = e.getMessage() != null ? e.getMessage() : e.toString();
        }

        final String err = error;
        final ComputerDetails done = pc;
        runOnUiThread(() -> {
            if (spinner != null) {
                spinner.dismiss();
            }
            if (err != null) {
                // A dialog stays on screen (a toast vanished before it could be read); closing it ends this screen.
                Dialog.displayDialog(this, "Falha ao parear", err + "\n\nConfira:\n• O PRO2SIR está aberto no PC e mostrando o QR code (ele vale 2 minutos e serve uma vez)\n• O celular e o PC estão na mesma rede Wi-Fi\n• O PRO2SIR mostra “serviço de transmissão conectado” no PC", true);
                return;
            } else {
                if (mtok != null && mtok.matches("[A-Za-z0-9_-]{16,64}")) { // token for the in-game bar's PC numbers
                    android.preference.PreferenceManager.getDefaultSharedPreferences(this).edit()
                            .putString("gb_mtok_" + done.uuid, mtok)
                            .putString("gb_mport_" + done.uuid, mport != null && mport.matches("\\d{2,5}") ? mport : "47996").apply();
                }
                Intent i = new Intent(this, AppView.class);
                i.putExtra(AppView.NAME_EXTRA, done.name);
                i.putExtra(AppView.UUID_EXTRA, done.uuid);
                i.putExtra(AppView.NEW_PAIR_EXTRA, true);
                startActivity(i);
            }
            finish();
        });
    }

    @Override
    protected void onDestroy() {
        if (bound) {
            unbindService(conn);
            bound = false;
        }
        super.onDestroy();
    }
}

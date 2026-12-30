package com.limelight;

import java.io.IOException;
import java.io.StringReader;
import java.util.HashSet;
import java.util.List;

import com.limelight.computers.ComputerManagerListener;
import com.limelight.computers.ComputerManagerService;
import com.limelight.grid.AppGridAdapter;
import com.limelight.nvstream.http.ComputerDetails;
import com.limelight.nvstream.http.NvApp;
import com.limelight.nvstream.http.NvHTTP;
import com.limelight.nvstream.http.PairingManager;
import com.limelight.preferences.PreferenceConfiguration;
import com.limelight.ui.AdapterFragment;
import com.limelight.ui.AdapterFragmentCallbacks;
import com.limelight.utils.CacheHelper;
import com.limelight.utils.Dialog;
import com.limelight.utils.ServerHelper;
import com.limelight.utils.ShortcutHelper;
import com.limelight.utils.SpinnerDialog;
import com.limelight.utils.UiHelper;

import android.app.Activity;
import android.app.Service;
import android.content.ComponentName;
import android.content.Intent;
import android.content.ServiceConnection;
import android.content.SharedPreferences;
import android.content.res.Configuration;
import android.graphics.Bitmap;
import android.graphics.drawable.BitmapDrawable;
import android.os.Build;
import android.os.Bundle;
import android.os.IBinder;
import android.view.ContextMenu;
import android.view.Menu;
import android.view.MenuItem;
import android.view.View;
import android.view.ContextMenu.ContextMenuInfo;
import android.widget.AbsListView;
import android.widget.AdapterView;
import android.widget.AdapterView.OnItemClickListener;
import android.widget.ImageView;
import android.widget.TextView;
import android.widget.Toast;
import android.widget.AdapterView.AdapterContextMenuInfo;

import org.xmlpull.v1.XmlPullParserException;

public class AppView extends Activity implements AdapterFragmentCallbacks {
    private AppGridAdapter appGridAdapter;
    private String uuidString;
    private ShortcutHelper shortcutHelper;

    private ComputerDetails computer;
    private ComputerManagerService.ApplistPoller poller;
    private SpinnerDialog blockingLoadSpinner;
    private String lastRawApplist;
    private int lastRunningAppId;
    private boolean suspendGridUpdates;
    private boolean inForeground;
    private boolean showHiddenApps;
    private HashSet<Integer> hiddenAppIds = new HashSet<>();

    private final static int START_OR_RESUME_ID = 1;
    private final static int QUIT_ID = 2;
    private final static int START_WITH_QUIT = 4;
    private final static int VIEW_DETAILS_ID = 5;
    private final static int CREATE_SHORTCUT_ID = 6;
    private final static int HIDE_APP_ID = 7;
    private final static int GB_BG_ID = 70;
    private final static int GB_BG_CLEAR_ID = 71;
    private final static int GB_SETTINGS_ID = 72;
    private final static int GB_PICK_PC_ID = 73;
    private final static int GB_LOGO_ID = 74;
    private final static int GB_LOGO_CLEAR_ID = 75;
    private final static int GB_PICK_BG = 7070;
    private final static int GB_PICK_LOGO = 7071;

    public final static String HIDDEN_APPS_PREF_FILENAME = "HiddenApps";

    public final static String NAME_EXTRA = "Name";
    public final static String UUID_EXTRA = "UUID";
    public final static String NEW_PAIR_EXTRA = "NewPair";
    public final static String SHOW_HIDDEN_APPS_EXTRA = "ShowHiddenApps";

    private ComputerManagerService.ComputerManagerBinder managerBinder;
    private final ServiceConnection serviceConnection = new ServiceConnection() {
        public void onServiceConnected(ComponentName className, IBinder binder) {
            final ComputerManagerService.ComputerManagerBinder localBinder =
                    ((ComputerManagerService.ComputerManagerBinder)binder);

            // Wait in a separate thread to avoid stalling the UI
            new Thread() {
                @Override
                public void run() {
                    // Wait for the binder to be ready
                    localBinder.waitForReady();

                    // Get the computer object
                    computer = localBinder.getComputer(uuidString);
                    if (computer == null) {
                        gbBackToPcs();
                        return;
                    }

                    // Add a launcher shortcut for this PC (forced, since this is user interaction)
                    shortcutHelper.createAppViewShortcut(computer, true, getIntent().getBooleanExtra(NEW_PAIR_EXTRA, false));
                    shortcutHelper.reportComputerShortcutUsed(computer);

                    try {
                        appGridAdapter = new AppGridAdapter(AppView.this,
                                PreferenceConfiguration.readPreferences(AppView.this),
                                computer, localBinder.getUniqueId(),
                                showHiddenApps);
                    } catch (Exception e) {
                        e.printStackTrace();
                        gbBackToPcs();
                        return;
                    }

                    appGridAdapter.updateHiddenApps(hiddenAppIds, true);

                    // Now make the binder visible. We must do this after appGridAdapter
                    // is set to prevent us from reaching updateUiWithServerinfo() and
                    // touching the appGridAdapter prior to initialization.
                    managerBinder = localBinder;

                    // Load the app grid with cached data (if possible).
                    // This must be done _before_ startComputerUpdates()
                    // so the initial serverinfo response can update the running
                    // icon.
                    populateAppGridWithCache();

                    // Start updates
                    startComputerUpdates();

                    runOnUiThread(new Runnable() {
                        @Override
                        public void run() {
                            if (isFinishing() || isChangingConfigurations()) {
                                return;
                            }

                            // Despite my best efforts to catch all conditions that could
                            // cause the activity to be destroyed when we try to commit
                            // I haven't been able to, so we have this try-catch block.
                            try {
                                getFragmentManager().beginTransaction()
                                        .replace(R.id.appFragmentContainer, new AdapterFragment())
                                        .commitAllowingStateLoss();
                            } catch (IllegalStateException e) {
                                e.printStackTrace();
                            }
                        }
                    });
                }
            }.start();
        }

        public void onServiceDisconnected(ComponentName className) {
            managerBinder = null;
        }
    };

    @Override
    public void onConfigurationChanged(Configuration newConfig) {
        super.onConfigurationChanged(newConfig);

        // If appGridAdapter is initialized, let it know about the configuration change.
        // If not, it will pick it up when it initializes.
        if (appGridAdapter != null) {
            // Update the app grid adapter to create grid items with the correct layout
            appGridAdapter.updateLayoutWithPreferences(this, PreferenceConfiguration.readPreferences(this));

            try {
                // Reinflate the app grid itself to pick up the layout change
                getFragmentManager().beginTransaction()
                        .replace(R.id.appFragmentContainer, new AdapterFragment())
                        .commitAllowingStateLoss();
            } catch (IllegalStateException e) {
                e.printStackTrace();
            }
        }
    }

    private void startComputerUpdates() {
        // Don't start polling if we're not bound or in the foreground
        if (managerBinder == null || !inForeground) {
            return;
        }

        managerBinder.startPolling(new ComputerManagerListener() {
            @Override
            public void notifyComputerUpdated(final ComputerDetails details) {
                // Do nothing if updates are suspended
                if (suspendGridUpdates) {
                    return;
                }

                // Don't care about other computers
                if (!details.uuid.equalsIgnoreCase(uuidString)) {
                    return;
                }

                if (details.state == ComputerDetails.State.OFFLINE) {
                    // The PC is unreachable now
                    AppView.this.runOnUiThread(new Runnable() {
                        @Override
                        public void run() {
                            // Display a toast to the user and quit the activity
                            Toast.makeText(AppView.this, getResources().getText(R.string.lost_connection), Toast.LENGTH_SHORT).show();
                            gbBackToPcs();
                        }
                    });

                    return;
                }

                // Close immediately if the PC is no longer paired
                if (details.state == ComputerDetails.State.ONLINE && details.pairState != PairingManager.PairState.PAIRED) {
                    AppView.this.runOnUiThread(new Runnable() {
                        @Override
                        public void run() {
                            // Disable shortcuts referencing this PC for now
                            shortcutHelper.disableComputerShortcut(details,
                                    getResources().getString(R.string.scut_not_paired));

                            // Display a toast to the user and quit the activity
                            Toast.makeText(AppView.this, getResources().getText(R.string.scut_not_paired), Toast.LENGTH_SHORT).show();
                            gbBackToPcs();
                        }
                    });

                    return;
                }

                // App list is the same or empty
                if (details.rawAppList == null || details.rawAppList.equals(lastRawApplist)) {

                    // Let's check if the running app ID changed
                    if (details.runningGameId != lastRunningAppId) {
                        // Update the currently running game using the app ID
                        lastRunningAppId = details.runningGameId;
                        updateUiWithServerinfo(details);
                    }

                    return;
                }

                lastRunningAppId = details.runningGameId;
                lastRawApplist = details.rawAppList;

                try {
                    updateUiWithAppList(NvHTTP.getAppListByReader(new StringReader(details.rawAppList)));
                    updateUiWithServerinfo(details);

                    if (blockingLoadSpinner != null) {
                        blockingLoadSpinner.dismiss();
                        blockingLoadSpinner = null;
                    }
                } catch (XmlPullParserException | IOException e) {
                    e.printStackTrace();
                }
            }
        });

        if (poller == null) {
            poller = managerBinder.createAppListPoller(computer);
        }
        poller.start();
    }

    private void stopComputerUpdates() {
        if (poller != null) {
            poller.stop();
        }

        if (managerBinder != null) {
            managerBinder.stopPolling();
        }

        if (appGridAdapter != null) {
            appGridAdapter.cancelQueuedOperations();
        }
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);

        // Assume we're in the foreground when created to avoid a race
        // between binding to CMS and onResume()
        inForeground = true;

        shortcutHelper = new ShortcutHelper(this);

        UiHelper.setLocale(this);

        setContentView(R.layout.activity_app_view);

        // Allow floating expanded PiP overlays while browsing apps
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            setShouldDockBigOverlays(false);
        }

        UiHelper.notifyNewRootView(this);
        UiHelper.gbImmersive(this);

        showHiddenApps = getIntent().getBooleanExtra(SHOW_HIDDEN_APPS_EXTRA, false) ||
                android.preference.PreferenceManager.getDefaultSharedPreferences(this).getBoolean(GbSettingsActivity.SHOW_HIDDEN, false);
        uuidString = getIntent().getStringExtra(UUID_EXTRA);

        SharedPreferences hiddenAppsPrefs = getSharedPreferences(HIDDEN_APPS_PREF_FILENAME, MODE_PRIVATE);
        for (String hiddenAppIdStr : hiddenAppsPrefs.getStringSet(uuidString, new HashSet<String>())) {
            hiddenAppIds.add(Integer.parseInt(hiddenAppIdStr));
        }

        String computerName = getIntent().getStringExtra(NAME_EXTRA);

        TextView label = findViewById(R.id.appListText);
        setTitle(computerName);
        label.setText(computerName);

        // The art goes under the system bars; text, carousel and hints stay clear of them
        findViewById(R.id.gb_root).setOnApplyWindowInsetsListener(new View.OnApplyWindowInsetsListener() {
            @Override
            public android.view.WindowInsets onApplyWindowInsets(View v, android.view.WindowInsets in) {
                // Bars are hidden (gbImmersive), but the legacy LAYOUT_STABLE flag still reports their size: keep clear of the camera only
                int l = 0, t = 0, r = 0, b = 0;
                if (android.os.Build.VERSION.SDK_INT >= 28 && in.getDisplayCutout() != null) {
                    android.view.DisplayCutout cut = in.getDisplayCutout();
                    l = cut.getSafeInsetLeft(); t = cut.getSafeInsetTop(); r = cut.getSafeInsetRight(); b = cut.getSafeInsetBottom();
                }
                gbInsetBottom = b;
                findViewById(R.id.gb_topbar).setPadding(gbDp(24) + l, gbDp(14) + t, gbDp(24) + r, 0);
                findViewById(R.id.gb_info).setPadding(gbDp(24) + l, t, 0, 0);
                findViewById(R.id.gb_hints).setPadding(0, 0, gbDp(20) + r, gbDp(10) + gbInsetBottom);
                findViewById(R.id.gb_carousel).setPadding(l, 0, r, 0);
                gbLayoutCarousel(false);
                return in;
            }
        });
        // Re-place the carousel whenever the screen size changes (rotation, split screen)
        findViewById(R.id.gb_root).addOnLayoutChangeListener(new View.OnLayoutChangeListener() {
            @Override
            public void onLayoutChange(View v, int l, int t, int r, int b, int ol, int ot, int or, int ob) {
                if (r - l != or - ol || b - t != ob - ot) {
                    v.post(new Runnable() {
                        @Override
                        public void run() {
                            gbLayoutCarousel(false);
                        }
                    });
                }
            }
        });

        gbSounds = new android.media.SoundPool.Builder().setMaxStreams(2)
                .setAudioAttributes(new android.media.AudioAttributes.Builder()
                        .setUsage(android.media.AudioAttributes.USAGE_ASSISTANCE_SONIFICATION)
                        .setContentType(android.media.AudioAttributes.CONTENT_TYPE_SONIFICATION).build())
                .build();
        gbMoveSound = gbSounds.load(this, R.raw.gb_move, 1);
        gbLaunchSound = gbSounds.load(this, R.raw.gb_launch, 1);

        // Demo mode (used only by the automated screenshot test): fake games, no PC needed
        if (getIntent().getBooleanExtra("gb_demo", false)) {
            gbDemo = true;
            label.setText("PC de demonstração");
            ComputerDetails demo = new ComputerDetails();
            demo.uuid = "demo";
            demo.name = "demo";
            appGridAdapter = new AppGridAdapter(this, PreferenceConfiguration.readPreferences(this), demo, "demo", false);
            String[] names = {"The Legend of Zelda: Ocarina of Time", "Hogwarts Legacy", "NBA 2K27", "EA SPORTS FC 26", "Forza Horizon 5", "Hades II", "Cyberpunk 2077", "Elden Ring"};
            int[] colors = {0xFF2E7D5B, 0xFF3B4A7A, 0xFF1E5AA8, 0xFF0E7C3A, 0xFFB0462A, 0xFF8A1C2B, 0xFFC9B21E, 0xFF6B5A3A};
            for (int i = 0; i < names.length; i++) {
                gbDemoCover(i + 1, colors[i], names[i]);
                appGridAdapter.addApp(new AppObject(new NvApp(names[i], i + 1, false)));
            }
            getFragmentManager().beginTransaction().replace(R.id.appFragmentContainer, new AdapterFragment()).commitAllowingStateLoss();
            return;
        }

        // Bind to the computer manager service
        bindService(new Intent(this, ComputerManagerService.class), serviceConnection,
                Service.BIND_AUTO_CREATE);
    }

    private void updateHiddenApps(boolean hideImmediately) {
        HashSet<String> hiddenAppIdStringSet = new HashSet<>();

        for (Integer hiddenAppId : hiddenAppIds) {
            hiddenAppIdStringSet.add(hiddenAppId.toString());
        }

        getSharedPreferences(HIDDEN_APPS_PREF_FILENAME, MODE_PRIVATE)
                .edit()
                .putStringSet(uuidString, hiddenAppIdStringSet)
                .apply();

        appGridAdapter.updateHiddenApps(hiddenAppIds, hideImmediately);
    }

    private void populateAppGridWithCache() {
        try {
            // Try to load from cache
            lastRawApplist = CacheHelper.readInputStreamToString(CacheHelper.openCacheFileForInput(getCacheDir(), "applist", uuidString));
            List<NvApp> applist = NvHTTP.getAppListByReader(new StringReader(lastRawApplist));
            updateUiWithAppList(applist);
            LimeLog.info("Loaded applist from cache");
        } catch (IOException | XmlPullParserException e) {
            if (lastRawApplist != null) {
                LimeLog.warning("Saved applist corrupted: "+lastRawApplist);
                e.printStackTrace();
            }
            LimeLog.info("Loading applist from the network");
            // We'll need to load from the network
            loadAppsBlocking();
        }
    }

    private void loadAppsBlocking() {
        blockingLoadSpinner = SpinnerDialog.displayDialog(this, getResources().getString(R.string.applist_refresh_title),
                getResources().getString(R.string.applist_refresh_msg), true);
    }

    @Override
    protected void onDestroy() {
        super.onDestroy();

        SpinnerDialog.closeDialogs(this);
        Dialog.closeDialogs();

        if (gbSounds != null) {
            gbSounds.release();
        }

        if (managerBinder != null) {
            unbindService(serviceConnection);
        }
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) UiHelper.gbImmersive(this); // bars come back after dialogs and menus
    }

    @Override
    protected void onResume() {
        super.onResume();
        GbUpdater.check(this);

        // Display a decoder crash notification if we've returned after a crash
        UiHelper.showDecoderCrashDialog(this);

        inForeground = true;
        if (findViewById(R.id.gb_sys) != null) {
            gbUpdateSys();
            findViewById(R.id.gb_root).post(gbAskGuest);
        }
        startComputerUpdates();
    }

    @Override
    protected void onPause() {
        super.onPause();

        inForeground = false;
        if (findViewById(R.id.gb_root) != null) findViewById(R.id.gb_root).removeCallbacks(gbAskGuest);
        stopComputerUpdates();
    }

    @Override
    public void onCreateContextMenu(ContextMenu menu, View v, ContextMenuInfo menuInfo) {
        super.onCreateContextMenu(menu, v, menuInfo);

        AdapterContextMenuInfo info = (AdapterContextMenuInfo) menuInfo;
        AppObject selectedApp = (AppObject) appGridAdapter.getItem(info.position);

        menu.setHeaderTitle(selectedApp.app.getAppName());

        if (lastRunningAppId != 0) {
            if (lastRunningAppId == selectedApp.app.getAppId()) {
                menu.add(Menu.NONE, START_OR_RESUME_ID, 1, getResources().getString(R.string.applist_menu_resume));
                menu.add(Menu.NONE, QUIT_ID, 2, getResources().getString(R.string.applist_menu_quit));
            }
            else {
                menu.add(Menu.NONE, START_WITH_QUIT, 1, getResources().getString(R.string.applist_menu_quit_and_start));
            }
        }

        // Only show the hide checkbox if this is not the currently running app or it's already hidden
        if (lastRunningAppId != selectedApp.app.getAppId() || selectedApp.isHidden) {
            MenuItem hideAppItem = menu.add(Menu.NONE, HIDE_APP_ID, 3, getResources().getString(R.string.applist_menu_hide_app));
            hideAppItem.setCheckable(true);
            hideAppItem.setChecked(selectedApp.isHidden);

        // PRO2SIR: the user's own background for this game
        menu.add(Menu.NONE, GB_BG_ID, 4, "Trocar fundo…");
        if (GbArt.hasCustom(this, selectedApp.app.getAppName(), false)) {
            menu.add(Menu.NONE, GB_BG_CLEAR_ID, 5, "Usar fundo automático");
        }
        menu.add(Menu.NONE, GB_LOGO_ID, 6, "Trocar logo… (PNG)");
        if (GbArt.hasCustom(this, selectedApp.app.getAppName(), true)) {
            menu.add(Menu.NONE, GB_LOGO_CLEAR_ID, 7, "Usar logo automática");
        }
        }

        menu.add(Menu.NONE, VIEW_DETAILS_ID, 4, getResources().getString(R.string.applist_menu_details));
        menu.add(Menu.NONE, GB_SETTINGS_ID, 9, "Configurações");
        menu.add(Menu.NONE, GB_PICK_PC_ID, 10, "Trocar de PC / parear outro");

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            // Only add an option to create shortcut if box art is loaded
            // and when we're in grid-mode (not list-mode).
            ImageView appImageView = info.targetView.findViewById(R.id.grid_image);
            if (appImageView != null) {
                // We have a grid ImageView, so we must be in grid-mode
                BitmapDrawable drawable = (BitmapDrawable)appImageView.getDrawable();
                if (drawable != null && drawable.getBitmap() != null) {
                    // We have a bitmap loaded too
                    menu.add(Menu.NONE, CREATE_SHORTCUT_ID, 5, getResources().getString(R.string.applist_menu_scut));
                }
            }
        }
    }

    @Override
    public void onContextMenuClosed(Menu menu) {
    }

    // The PC screen is no longer in the back stack (it opens the games directly), so reopen it explicitly.
    private void gbBackToPcs() {
        startActivity(new Intent(this, PcView.class).putExtra(PcView.GB_PICK_PC, true));
        finish();
    }

    @Override
    public boolean onContextItemSelected(MenuItem item) {
        AdapterContextMenuInfo info = (AdapterContextMenuInfo) item.getMenuInfo();
        return gbAction(item.getItemId(), (AppObject) appGridAdapter.getItem(info.position), info.targetView)
                || super.onContextItemSelected(item);
    }

    // Shared by the long-press menu and the PRO2SIR options panel.
    private boolean gbAction(int id, final AppObject app, View target) {
        switch (id) {
            case START_WITH_QUIT: {
                AppObject open = gbRunning();
                String openName = open != null ? open.app.getAppName() : "Outro jogo";
                GbSheet.confirm(this, "Fechar o jogo que está aberto?", openName + " está aberto no PC. O que não foi salvo nele se perde.",
                        "Fechar e abrir " + app.app.getAppName(), () -> {
                            gbPlay(gbLaunchSound);
                            if (!gbDemo) ServerHelper.doStart(AppView.this, app.app, computer, managerBinder);
                        });
                return true;
            }

            case START_OR_RESUME_ID:
                // Resume is the same as start for us
                ServerHelper.doStart(AppView.this, app.app, computer, managerBinder);
                return true;

            case QUIT_ID:
                // Display a confirmation dialog first
                UiHelper.displayQuitConfirmationDialog(this, new Runnable() {
                    @Override
                    public void run() {
                        suspendGridUpdates = true;
                        ServerHelper.doQuit(AppView.this, computer,
                                app.app, managerBinder, new Runnable() {
                            @Override
                            public void run() {
                                // Trigger a poll immediately
                                suspendGridUpdates = false;
                                if (poller != null) {
                                    poller.pollNow();
                                }
                            }
                        });
                    }
                }, null);
                return true;

            case VIEW_DETAILS_ID:
                Dialog.displayDialog(AppView.this, getResources().getString(R.string.title_details), app.app.toString(), false);
                return true;

            case GB_BG_ID:
                gbBgFor = app.app.getAppName();
                startActivityForResult(new Intent(this, GbImagePicker.class).putExtra(GbImagePicker.EXTRA_TITLE, "Fundo de " + gbBgFor), GB_PICK_BG);
                return true;

            case GB_LOGO_ID:
                gbBgFor = app.app.getAppName();
                startActivityForResult(new Intent(this, GbImagePicker.class).putExtra(GbImagePicker.EXTRA_TITLE, "Logo de " + gbBgFor + " (PNG transparente fica melhor)"), GB_PICK_LOGO);
                return true;

            case GB_LOGO_CLEAR_ID:
                GbArt.clearCustom(this, app.app.getAppName(), true);
                gbArtAt = -60_000; // tell the PC
                gbArtFor = "";
                gbShowSelected(true);
                return true;

            case GB_PICK_PC_ID:
                gbBackToPcs();
                return true;

            case GB_SETTINGS_ID:
                startActivity(GbSettingsActivity.open(this, computer));
                return true;

            case GB_BG_CLEAR_ID:
                GbArt.clearCustom(this, app.app.getAppName(), false);
                gbArtAt = -60_000; // tell the PC
                gbArtFor = "";
                gbShowSelected(true);
                return true;

            case HIDE_APP_ID:
                if (app.isHidden) {
                    // Transitioning hidden to shown
                    hiddenAppIds.remove(app.app.getAppId());
                }
                else {
                    // Transitioning shown to hidden
                    hiddenAppIds.add(app.app.getAppId());
                }
                updateHiddenApps(true); // PRO2SIR: hidden games disappear right away
                return true;

            case CREATE_SHORTCUT_ID:
                if (target == null) return false;
                ImageView appImageView = target.findViewById(R.id.grid_image);
                Bitmap appBits = ((BitmapDrawable)appImageView.getDrawable()).getBitmap();
                shortcutHelper.createPinnedGameShortcut(computer, app.app, appBits, new Runnable() {
                    @Override
                    public void run() {
                        Toast.makeText(AppView.this, getResources().getString(R.string.unable_to_pin_shortcut), Toast.LENGTH_LONG).show();
                    }
                });
                return true;

            default:
                return false;
        }
    }

    private void updateUiWithServerinfo(final ComputerDetails details) {
        AppView.this.runOnUiThread(new Runnable() {
            @Override
            public void run() {
                boolean updated = false;

                    // Look through our current app list to tag the running app
                for (int i = 0; i < appGridAdapter.getCount(); i++) {
                    AppObject existingApp = (AppObject) appGridAdapter.getItem(i);

                    // There can only be one or zero apps running.
                    if (existingApp.isRunning &&
                            existingApp.app.getAppId() == details.runningGameId) {
                        // This app was running and still is, so we're done now
                        return;
                    }
                    else if (existingApp.app.getAppId() == details.runningGameId) {
                        // This app wasn't running but now is
                        existingApp.isRunning = true;
                        updated = true;
                    }
                    else if (existingApp.isRunning) {
                        // This app was running but now isn't
                        existingApp.isRunning = false;
                        updated = true;
                    }
                    else {
                        // This app wasn't running and still isn't
                    }
                }

                if (updated) {
                    appGridAdapter.notifyDataSetChanged();
                }
            }
        });
    }

    private void updateUiWithAppList(final List<NvApp> appList) {
        AppView.this.runOnUiThread(new Runnable() {
            @Override
            public void run() {
                boolean updated = false;

                // First handle app updates and additions
                for (NvApp app : appList) {
                    boolean foundExistingApp = false;

                    // Try to update an existing app in the list first
                    for (int i = 0; i < appGridAdapter.getCount(); i++) {
                        AppObject existingApp = (AppObject) appGridAdapter.getItem(i);
                        if (existingApp.app.getAppId() == app.getAppId()) {
                            // Found the app; update its properties
                            if (!existingApp.app.getAppName().equals(app.getAppName())) {
                                existingApp.app.setAppName(app.getAppName());
                                updated = true;
                            }

                            foundExistingApp = true;
                            break;
                        }
                    }

                    if (!foundExistingApp) {
                        // This app must be new
                        appGridAdapter.addApp(new AppObject(app));

                        // We could have a leftover shortcut from last time this PC was paired
                        // or if this app was removed then added again. Enable those shortcuts
                        // again if present.
                        shortcutHelper.enableAppShortcut(computer, app);

                        updated = true;
                    }
                }

                // Next handle app removals
                int i = 0;
                while (i < appGridAdapter.getCount()) {
                    boolean foundExistingApp = false;
                    AppObject existingApp = (AppObject) appGridAdapter.getItem(i);

                    // Check if this app is in the latest list
                    for (NvApp app : appList) {
                        if (existingApp.app.getAppId() == app.getAppId()) {
                            foundExistingApp = true;
                            break;
                        }
                    }

                    // This app was removed in the latest app list
                    if (!foundExistingApp) {
                        shortcutHelper.disableAppShortcut(computer, existingApp.app, "Jogo removido do PC");
                        appGridAdapter.removeApp(existingApp);
                        updated = true;

                        // Check this same index again because the item at i+1 is now at i after
                        // the removal
                        continue;
                    }

                    // Move on to the next item
                    i++;
                }

                if (updated) {
                    appGridAdapter.notifyDataSetChanged();
                }
            }
        });
    }

    @Override
    public int getAdapterFragmentLayoutId() {
        return R.layout.gb_strip_view;
    }

    @Override
    public void receiveAbsListView(final AbsListView listView) {
        gbList = listView;
        listView.setAdapter(appGridAdapter);
        gbFitStrip();
        // The list is only the invisible navigation backbone: touch goes to the carousel
        listView.setOnTouchListener(new View.OnTouchListener() {
            @Override
            public boolean onTouch(View v, android.view.MotionEvent e) {
                return true;
            }
        });
        listView.setOnItemClickListener(new OnItemClickListener() {
            @Override
            public void onItemClick(AdapterView<?> arg0, View arg1, int pos, long id) {
                AppObject app = (AppObject) appGridAdapter.getItem(pos);
                // Another game open: the same question as the Link ("Fechar X e abrir Y?"); this one open: back to it
                if (lastRunningAppId != 0 && lastRunningAppId != app.app.getAppId()) {
                    gbAction(START_WITH_QUIT, app, arg1);
                } else {
                    gbPlay(gbLaunchSound);
                    if (!gbDemo) {
                        ServerHelper.doStart(AppView.this, app.app, computer, managerBinder);
                    }
                }
            }
        });
        findViewById(R.id.gb_desktop).setOnClickListener(v -> gbDesktop());
        findViewById(R.id.gb_watch).setOnClickListener(v -> gbWatchGuest());
        appGridAdapter.registerDataSetObserver(new android.database.DataSetObserver() {
            @Override
            public void onChanged() {
                gbFitStrip();
                int checked = listView.getCheckedItemPosition();
                if (appGridAdapter.getCount() > 0 && (checked == AbsListView.INVALID_POSITION || checked >= appGridAdapter.getCount())) {
                    listView.setItemChecked(0, true);
                }
                gbBuildCarousel();
                gbShowSelected(false);
                gbShowDesktopButton();
            }
        });
        if (appGridAdapter.getCount() > 0 && listView.getCheckedItemPosition() == AbsListView.INVALID_POSITION) {
            listView.setItemChecked(0, true); // games already loaded before the list existed
        }
        gbBuildCarousel();
        gbShowSelected(false);

        // Swipe the carousel with a finger
        final android.view.GestureDetector swipe = new android.view.GestureDetector(this, new android.view.GestureDetector.SimpleOnGestureListener() {
            @Override
            public boolean onDown(android.view.MotionEvent e) {
                return true;
            }

            @Override
            public boolean onFling(android.view.MotionEvent e1, android.view.MotionEvent e2, float vx, float vy) {
                if (Math.abs(vx) > Math.abs(vy)) {
                    gbMove(vx < 0 ? 1 : -1);
                    return true;
                }
                return false;
            }
        });
        findViewById(R.id.gb_carousel).setOnTouchListener(new View.OnTouchListener() {
            @Override
            public boolean onTouch(View v, android.view.MotionEvent e) {
                return swipe.onTouchEvent(e);
            }
        });
        // The hints double as touch buttons (the whole badge + text)
        findViewById(R.id.gb_playBtn).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                gbLaunch();
            }
        });
        findViewById(R.id.gb_optsBtn).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                gbOptions();
            }
        });
        findViewById(R.id.gb_settings).setOnClickListener(v -> gbAction(GB_SETTINGS_ID, null, null));
        findViewById(R.id.gb_settingsBtn).setOnClickListener(v -> gbAction(GB_SETTINGS_ID, null, null));
        findViewById(R.id.gb_closeHint).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                gbCloseRunning();
            }
        });
        registerForContextMenu(listView);
        listView.requestFocus();
    }

    // --- PRO2SIR console-style screen: carousel, game art, sounds and demo mode ---
    private AbsListView gbList;
    private android.media.SoundPool gbSounds;
    private int gbMoveSound, gbLaunchSound;
    private boolean gbDemo;
    private final java.util.ArrayList<View> gbCards = new java.util.ArrayList<>();
    private final java.util.ArrayList<Integer> gbLastOffset = new java.util.ArrayList<>();
    private String gbArtFor = "";
    private int gbInsetBottom;
    private String gbBgFor;

    @Override
    protected void onActivityResult(int requestCode, int resultCode, Intent data) {
        super.onActivityResult(requestCode, resultCode, data);
        boolean logo = requestCode == GB_PICK_LOGO;
        if ((requestCode == GB_PICK_BG || logo) && resultCode == RESULT_OK && data != null && data.getData() != null && gbBgFor != null) {
            try {
                GbArt.setCustom(this, gbBgFor, getContentResolver().openInputStream(data.getData()), logo);
                gbArtAt = -60_000; // tell the PC
                gbArtFor = "";
                gbShowSelected(true);
            } catch (Exception e) {
                android.widget.Toast.makeText(this, "Não foi possível usar essa imagem", android.widget.Toast.LENGTH_LONG).show();
            }
        }
    }

    private int gbDp(float dp) {
        return Math.round(dp * getResources().getDisplayMetrics().density);
    }

    private int gbSel() {
        return gbList == null ? AbsListView.INVALID_POSITION : gbList.getCheckedItemPosition();
    }

    private int gbWrap(int pos) {
        int n = appGridAdapter.getCount();
        return n == 0 ? 0 : ((pos % n) + n) % n;
    }

    // One row of covers (the hidden backbone) wide enough to hold every game, so all their covers load.
    private void gbFitStrip() {
        if (!(gbList instanceof android.widget.GridView)) {
            return;
        }
        android.widget.GridView g = (android.widget.GridView) gbList;
        int n = Math.max(1, appGridAdapter.getCount());
        g.setNumColumns(n);
        android.view.ViewGroup.LayoutParams lp = g.getLayoutParams();
        int w = n * gbDp(96) + (n - 1) * gbDp(4) + gbDp(32);
        if (lp != null && (lp.width != w || lp.height != gbDp(150))) {
            lp.width = w;
            lp.height = gbDp(150);
            g.setLayoutParams(lp);
        }
    }

    private void gbMove(int delta) {
        int n = appGridAdapter.getCount();
        if (n > 1) {
            gbSelect(gbWrap(gbSel() + delta)); // wraps: right on the last game goes to the first
        }
    }

    private void gbSelect(int pos) {
        gbList.setItemChecked(pos, true);
        gbList.setSelection(pos);
        gbPlay(gbMoveSound);
        gbShowSelected(true);
    }

    private void gbLaunch() {
        int pos = gbSel();
        if (pos != AbsListView.INVALID_POSITION && pos < appGridAdapter.getCount()) {
            gbList.performItemClick(gbList.getChildAt(pos - gbList.getFirstVisiblePosition()), pos, pos);
        }
    }

    // Starts the PC's desktop (the "Desktop" app), shown as a top-bar button instead of a game card.
    private void gbDesktop() {
        AppObject d = appGridAdapter == null ? null : appGridAdapter.getDesktop();
        if (d == null || gbDemo) return;
        gbPlay(gbLaunchSound);
        ServerHelper.doStart(this, d.app, computer, managerBinder);
    }

    // Who is playing on the PC as a guest (PRO2SIR on the PC tells); null = nobody.
    private String gbGuest;
    private long gbArtAt = -60_000; // when the chosen pictures were last compared with the PC's
    private final Runnable gbAskGuest = new Runnable() {
        @Override
        public void run() {
            final android.content.SharedPreferences p = android.preference.PreferenceManager.getDefaultSharedPreferences(AppView.this);
            final String token = computer == null ? null : GbHud.token(p, computer.uuid);
            if (token != null && computer.activeAddress != null) {
                final String url = GbHud.url(p, computer.activeAddress.address, computer.uuid);
                if (appGridAdapter != null && android.os.SystemClock.elapsedRealtime() - gbArtAt > 60_000) {
                    gbArtAt = android.os.SystemClock.elapsedRealtime();
                    java.util.List<String> names = new java.util.ArrayList<>();
                    for (int i = 0; i < appGridAdapter.getCount(); i++) names.add(((AppObject) appGridAdapter.getItem(i)).app.getAppName());
                    GbArt.sync(getApplicationContext(), url.replace("/metrics", ""), token, names, () -> {
                        if (isFinishing()) return;
                        gbArtFor = "";
                        gbShowSelected(true);
                    });
                }
                new Thread(() -> {
                    org.json.JSONObject m = GbHud.fetch(url, token), on = m == null ? null : m.optJSONObject("playing");
                    final String who = on == null ? null : on.optString("who", null);
                    runOnUiThread(() -> gbShowGuest(who));
                }).start();
            }
            findViewById(R.id.gb_root).postDelayed(this, 4000);
        }
    };

    private void gbShowGuest(String who) {
        if (isFinishing() || java.util.Objects.equals(who, gbGuest)) return;
        gbGuest = who;
        TextView v = findViewById(R.id.gb_watch);
        v.setVisibility(who == null ? View.GONE : View.VISIBLE);
        if (who != null) {
            v.setText("X  ● " + who + " está jogando · Assistir");
            v.setContentDescription(who + " está jogando. Assistir");
            gbPlay(gbMoveSound);
        }
        gbShowDesktopButton();
        gbShowSelected(false);
    }

    // X: watch the guest while someone plays, the PC's desktop otherwise
    private void gbShowDesktopButton() {
        findViewById(R.id.gb_desktop).setVisibility(gbGuest == null && appGridAdapter != null && appGridAdapter.getDesktop() != null ? View.VISIBLE : View.GONE);
    }

    private void gbWatchGuest() {
        for (int i = 0; appGridAdapter != null && i < appGridAdapter.getCount(); i++) {
            AppObject a = (AppObject) appGridAdapter.getItem(i);
            if (a.app.getAppId() == lastRunningAppId) {
                gbWatch(a);
                return;
            }
        }
    }

    private void gbWatch(AppObject app) {
        if (computer.state == ComputerDetails.State.OFFLINE || computer.activeAddress == null || managerBinder == null) return;
        GbSheet.beforePlaying(this, () -> startActivity(ServerHelper.createStartIntent(this, app.app, computer, managerBinder).putExtra(Game.EXTRA_GB_WATCH, true)));
    }

    // The game open on the PC, or null.
    private AppObject gbRunning() {
        for (int i = 0; appGridAdapter != null && i < appGridAdapter.getCount(); i++) {
            AppObject a = (AppObject) appGridAdapter.getItem(i);
            if (a.isRunning) return a;
        }
        return null;
    }

    // View button or the "Fechar ..." hint: closes the game open on the PC, whichever cover is selected.
    private void gbCloseRunning() {
        AppObject open = gbRunning();
        if (open != null) gbAction(QUIT_ID, open, null);
    }

    // Y / long press: PRO2SIR options panel for the selected game, grouped by what you want to do.
    private void gbOptions() {
        int pos = gbSel();
        if (appGridAdapter == null || pos < 0 || pos >= appGridAdapter.getCount()) return;
        final AppObject app = (AppObject) appGridAdapter.getItem(pos);
        String name = app.app.getAppName();
        boolean running = lastRunningAppId != 0 && lastRunningAppId == app.app.getAppId();
        GbSheet s = new GbSheet(this, name, running ? (gbGuest != null ? gbGuest + " está jogando" : "Aberto no PC agora") : null);
        if (running) {
            s.action("Voltar ao jogo", null, () -> gbAction(START_OR_RESUME_ID, app, null)).icon(R.drawable.gb_i_play);
            // someone else (a guest on another PC) may be playing it: watch without touching the game
            s.action(gbGuest != null ? "Assistir " + gbGuest : "Assistir (só ver, sem mexer no jogo)", null, () -> gbWatch(app)).icon(R.drawable.gb_i_eye);
            s.danger("Fechar o jogo no PC", () -> gbAction(QUIT_ID, app, null)).icon(R.drawable.gb_i_close);
        } else if (lastRunningAppId != 0) {
            s.action("Jogar (fecha o jogo aberto)", null, () -> gbAction(START_WITH_QUIT, app, null)).icon(R.drawable.gb_i_play);
        } else {
            s.action("Jogar", null, () -> gbAction(START_OR_RESUME_ID, app, null)).icon(R.drawable.gb_i_play);
        }
        boolean ownBg = GbArt.hasCustom(this, name, false), ownLogo = GbArt.hasCustom(this, name, true);
        s.sub("Fundo", ownBg ? "Seu" : "Automático", () -> gbArtChoice(app, false)).icon(R.drawable.gb_i_image);
        s.sub("Logo", ownLogo ? "Sua" : "Automática", () -> gbArtChoice(app, true)).icon(R.drawable.gb_i_logo);
        s.sub("Perfil deste jogo", GbProfiles.has(android.preference.PreferenceManager.getDefaultSharedPreferences(this), uuidString, name) ? "Próprio" : "Geral",
                () -> GbProfiles.edit(this, uuidString, name, null)).icon(R.drawable.gb_i_cog);
        if (!running || app.isHidden) {
            s.action(app.isHidden ? "Mostrar neste celular" : "Ocultar neste celular", null, () -> gbAction(HIDE_APP_ID, app, null)).icon(R.drawable.gb_i_eye);
        }
        // the home-screen shortcut lived in the old long-press menu (A with a game open), which no longer opens
        View cover = gbList == null ? null : gbList.getChildAt(pos - gbList.getFirstVisiblePosition());
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && gbCoverOf(pos) != null && cover != null && cover.findViewById(R.id.grid_image) != null)
            s.action("Atalho na tela inicial", null, () -> gbAction(CREATE_SHORTCUT_ID, app, cover)).icon(R.drawable.gb_i_play);
        s.show();
    }

    // Background and logo work the same way: your own image or the automatic one.
    private void gbArtChoice(AppObject app, boolean logo) {
        String what = logo ? "Logo" : "Fundo";
        boolean own = GbArt.hasCustom(this, app.app.getAppName(), logo);
        GbSheet s = new GbSheet(this, what + " de " + app.app.getAppName(),
                logo ? "Uma imagem PNG com fundo transparente fica melhor." : "A imagem atrás do carrossel quando este jogo está selecionado.");
        s.action("Escolher do celular", null, () -> gbAction(logo ? GB_LOGO_ID : GB_BG_ID, app, null)).icon(R.drawable.gb_i_image);
        s.action(logo ? "Usar a automática" : "Usar o automático", own ? null : "Em uso",
                () -> { if (own) gbAction(logo ? GB_LOGO_CLEAR_ID : GB_BG_CLEAR_ID, app, null); }).icon(R.drawable.gb_i_again);
        s.show();
    }

    @Override
    public boolean dispatchKeyEvent(android.view.KeyEvent e) {
        // Console controls, handled before the hidden list sees them: left/right loop, A plays, Y options
        int k = e.getKeyCode();
        boolean right = k == android.view.KeyEvent.KEYCODE_DPAD_RIGHT || k == android.view.KeyEvent.KEYCODE_BUTTON_R1;
        boolean move = right || k == android.view.KeyEvent.KEYCODE_DPAD_LEFT || k == android.view.KeyEvent.KEYCODE_BUTTON_L1;
        boolean desk = k == android.view.KeyEvent.KEYCODE_BUTTON_X;
        boolean close = k == android.view.KeyEvent.KEYCODE_BUTTON_SELECT;
        boolean play = k == android.view.KeyEvent.KEYCODE_BUTTON_A || k == android.view.KeyEvent.KEYCODE_DPAD_CENTER || k == android.view.KeyEvent.KEYCODE_ENTER;
        boolean opts = k == android.view.KeyEvent.KEYCODE_BUTTON_Y;
        boolean settings = k == android.view.KeyEvent.KEYCODE_BUTTON_START || k == android.view.KeyEvent.KEYCODE_MENU;
        boolean stay = k == android.view.KeyEvent.KEYCODE_BUTTON_B; // B doesn't leave the app (as on the Link)
        if (gbList != null && (move || play || opts || desk || close || settings || stay)) {
            if (e.getAction() == android.view.KeyEvent.ACTION_DOWN) {
                if (settings && e.getRepeatCount() == 0) {
                    gbAction(GB_SETTINGS_ID, null, null);
                } else if (close && e.getRepeatCount() == 0) {
                    gbCloseRunning();
                } else if (move) {
                    gbMove(right ? 1 : -1);
                } else if (desk && e.getRepeatCount() == 0) {
                    if (gbGuest != null) gbWatchGuest(); else gbDesktop();
                } else if (play && e.getRepeatCount() == 0) {
                    gbLaunch();
                } else if (opts && e.getRepeatCount() == 0) {
                    gbOptions();
                }
            }
            return true;
        }
        return super.dispatchKeyEvent(e);
    }

    private android.graphics.Bitmap gbCoverOf(int pos) {
        View c = gbList == null ? null : gbList.getChildAt(pos - gbList.getFirstVisiblePosition());
        ImageView iv = c == null ? null : (ImageView) c.findViewById(R.id.grid_image);
        android.graphics.drawable.Drawable d = iv == null ? null : iv.getDrawable();
        if (!(d instanceof android.graphics.drawable.BitmapDrawable) || iv.getVisibility() != View.VISIBLE) {
            return null;
        }
        return ((android.graphics.drawable.BitmapDrawable) d).getBitmap();
    }

    // One card per game; placed by gbLayoutCarousel.
    private void gbBuildCarousel() {
        android.widget.FrameLayout box = findViewById(R.id.gb_carousel);
        int n = appGridAdapter.getCount();
        while (gbCards.size() > n) {
            box.removeView(gbCards.remove(gbCards.size() - 1));
            gbLastOffset.remove(gbLastOffset.size() - 1);
        }
        while (gbCards.size() < n) {
            final int idx = gbCards.size();
            android.widget.FrameLayout card = new android.widget.FrameLayout(this);
            card.setBackgroundResource(R.drawable.gb_cover_shape);
            card.setClipToOutline(true);
            ImageView iv = new ImageView(this);
            iv.setScaleType(ImageView.ScaleType.CENTER_CROP);
            card.addView(iv, new android.widget.FrameLayout.LayoutParams(-1, -1));
            TextView name = new TextView(this);
            name.setTextColor(GbSheet.TEXT);
            name.setTextSize(12);
            name.setTypeface(android.graphics.Typeface.DEFAULT_BOLD);
            name.setPadding(gbDp(10), gbDp(10), gbDp(10), gbDp(10));
            card.addView(name, new android.widget.FrameLayout.LayoutParams(-1, -2, android.view.Gravity.BOTTOM));
            card.setOnClickListener(new View.OnClickListener() {
                @Override
                public void onClick(View v) {
                    if (idx == gbSel()) {
                        gbLaunch();
                    } else {
                        gbSelect(idx);
                    }
                }
            });
            card.setOnLongClickListener(new View.OnLongClickListener() {
                @Override
                public boolean onLongClick(View v) {
                    if (idx != gbSel()) {
                        gbSelect(idx);
                    }
                    gbOptions();
                    return true;
                }
            });
            box.addView(card);
            gbCards.add(card);
            gbLastOffset.add(Integer.MAX_VALUE);
        }
        gbFillCards();
    }

    // Covers and names (covers load asynchronously, so this is called again later)
    private void gbFillCards() {
        for (int i = 0; i < gbCards.size(); i++) {
            android.widget.FrameLayout card = (android.widget.FrameLayout) gbCards.get(i);
            android.graphics.Bitmap b = gbCoverOf(i);
            ((ImageView) card.getChildAt(0)).setImageBitmap(b);
            ((TextView) card.getChildAt(1)).setText(b == null ? ((AppObject) appGridAdapter.getItem(i)).app.getAppName() : "");
        }
    }

    // Selected cover big in the center; the others shrink and fade with distance (up to 3 on each side).
    private void gbLayoutCarousel(boolean animate) {
        View box = findViewById(R.id.gb_carousel);
        int W = box.getWidth(), H = box.getHeight(), n = gbCards.size(), sel = gbSel();
        if (W == 0 || n == 0 || sel == AbsListView.INVALID_POSITION) {
            return;
        }
        int h = (int) (H * 0.28f), w = h * 3 / 4;
        float gap = w * 1.12f;
        int bottom = gbDp(10 + 48 + 16) + gbInsetBottom; // above the 48 dp button hints, with a gap
        float[] alpha = {1f, 0.72f, 0.42f, 0.18f};
        for (int i = 0; i < n; i++) {
            View c = gbCards.get(i);
            int d = i - sel; // shortest way around the loop
            if (d > n / 2) {
                d -= n;
            } else if (d < -(n - 1) / 2) {
                d += n;
            }
            int ad = Math.abs(d);
            android.widget.FrameLayout.LayoutParams lp = (android.widget.FrameLayout.LayoutParams) c.getLayoutParams();
            if (lp.width != w || lp.height != h) {
                lp.width = w;
                lp.height = h;
                lp.gravity = android.view.Gravity.BOTTOM | android.view.Gravity.LEFT;
                lp.bottomMargin = bottom;
                c.setLayoutParams(lp);
            }
            c.setPivotX(w / 2f);
            c.setPivotY(h);
            float x = W / 2f - w / 2f + d * gap + Math.signum(d) * w * 0.22f;
            float scale = d == 0 ? 1.38f : 1f - 0.05f * ad;
            float a = ad < alpha.length ? alpha[ad] : 0f;
            c.setElevation(d == 0 ? gbDp(18) : Math.max(0, gbDp(4) - ad)); // the selected one stands out by size, light and shadow
            ((ImageView) ((android.widget.FrameLayout) c).getChildAt(0)).setColorFilter(d == 0 ? null : gbDim(ad));
            c.setVisibility(a > 0 ? View.VISIBLE : View.INVISIBLE);
            Integer last = gbLastOffset.get(i);
            boolean jump = last == Integer.MAX_VALUE || Math.abs(last - d) > 1; // crossing the loop seam
            gbLastOffset.set(i, d);
            if (animate && !jump) {
                c.animate().translationX(x).scaleX(scale).scaleY(scale).alpha(a).setDuration(220)
                        .setInterpolator(new android.view.animation.DecelerateInterpolator(1.6f)).start();
            } else {
                c.animate().cancel();
                c.setTranslationX(x);
                c.setScaleX(scale);
                c.setScaleY(scale);
                c.setAlpha(a);
            }
        }
    }

    private android.graphics.ColorFilter gbDim(int distance) {
        float k = 1f - 0.18f * distance; // darker farther away
        android.graphics.ColorMatrix m = new android.graphics.ColorMatrix();
        m.setSaturation(1f - 0.25f * distance);
        android.graphics.ColorMatrix dark = new android.graphics.ColorMatrix(new float[]{k, 0, 0, 0, 0, 0, k, 0, 0, 0, 0, 0, k, 0, 0, 0, 0, 0, 1, 0});
        m.postConcat(dark);
        return new android.graphics.ColorMatrixColorFilter(m);
    }

    private void gbShowSelected(final boolean animate) {
        if (gbList == null) {
            return;
        }
        gbList.removeCallbacks(gbRetryCover);
        final int pos = gbSel();
        if (pos == AbsListView.INVALID_POSITION || pos >= appGridAdapter.getCount()) {
            return;
        }
        final AppObject app = (AppObject) appGridAdapter.getItem(pos);
        final String name = app.app.getAppName();
        ((TextView) findViewById(R.id.gb_selTitle)).setText(name);
        ((TextView) findViewById(R.id.gb_desc)).setText(app.isRunning ? (gbGuest != null ? "● " + gbGuest + " está jogando" : "● Em execução no PC") : "Pronto para jogar no PC");
        ((TextView) findViewById(R.id.gb_play)).setText(app.isRunning && gbGuest == null ? "Voltar ao jogo" : "Jogar");
        AppObject open = gbRunning(); // shown on every cover, so a game left open is never hidden behind another one
        findViewById(R.id.gb_closeHint).setVisibility(open != null ? View.VISIBLE : View.GONE);
        if (open != null) ((TextView) findViewById(R.id.gb_close)).setText("Fechar " + open.app.getAppName());
        gbFillCards();
        gbLayoutCarousel(animate);
        gbUpdateSys();

        // Background: blurred cover right away, then the game's official art when it arrives
        android.graphics.Bitmap cover = gbCoverOf(pos);
        if (!name.equals(gbArtFor)) {
            gbArtFor = name;
            ((ImageView) findViewById(R.id.gb_logo)).setVisibility(View.GONE);
            findViewById(R.id.gb_selTitle).setVisibility(View.VISIBLE);
            if (cover != null) {
                gbCrossfade(gbBlur(cover), animate);
            }
            GbArt.load(this, name, new GbArt.Callback() {
                @Override
                public void onArt(String n, android.graphics.Bitmap hero, android.graphics.Bitmap logo) {
                    if (!n.equals(gbArtFor)) {
                        return; // the user moved on
                    }
                    if (hero != null) {
                        gbCrossfade(hero, true);
                    }
                    if (logo != null) {
                        ImageView lv = findViewById(R.id.gb_logo);
                        lv.setImageBitmap(logo);
                        lv.setVisibility(View.VISIBLE);
                        findViewById(R.id.gb_selTitle).setVisibility(View.GONE);
                    }
                }
            });
        }
        if (cover == null) { // covers still loading: try again shortly
            gbList.postDelayed(gbRetryCover, 400);
        }
    }

    // Only one is pending at a time (gbShowSelected cancels the previous one), and while a game or another screen is in
    // front it just waits.
    private final Runnable gbRetryCover = new Runnable() {
        @Override
        public void run() {
            if (inForeground) {
                gbArtFor = "";
                gbShowSelected(false);
            } else {
                gbList.postDelayed(this, 400);
            }
        }
    };

    private android.graphics.Bitmap gbBlur(android.graphics.Bitmap src) {
        // HARDWARE bitmaps can't be read or scaled: use a software copy (slow, so only for the cover being blurred)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && src.getConfig() == android.graphics.Bitmap.Config.HARDWARE) {
            src = src.copy(android.graphics.Bitmap.Config.ARGB_8888, false);
        }
        // Cheap blur: shrink a lot, then let the ImageView scale it back up with filtering
        android.graphics.Bitmap tiny = android.graphics.Bitmap.createScaledBitmap(src, 12, 16, true);
        return android.graphics.Bitmap.createScaledBitmap(tiny, 240, 320, true);
    }

    private void gbCrossfade(android.graphics.Bitmap b, boolean animate) {
        final ImageView art = findViewById(R.id.gb_art), next = findViewById(R.id.gb_art_next);
        if (!animate) {
            art.setImageBitmap(b);
            return;
        }
        next.animate().cancel();
        next.setImageBitmap(b);
        next.setAlpha(0f);
        final android.graphics.Bitmap bmp = b;
        next.animate().alpha(1f).setDuration(320).withEndAction(new Runnable() {
            @Override
            public void run() {
                art.setImageBitmap(bmp);
                next.setAlpha(0f);
            }
        }).start();
    }

    // Top-right status: stream quality and the controller in use
    private void gbUpdateSys() {
        PreferenceConfiguration prefs = PreferenceConfiguration.readPreferences(this);
        String pad = null;
        for (int id : android.view.InputDevice.getDeviceIds()) {
            android.view.InputDevice dev = android.view.InputDevice.getDevice(id);
            if (dev != null && (dev.getSources() & android.view.InputDevice.SOURCE_GAMEPAD) == android.view.InputDevice.SOURCE_GAMEPAD) {
                pad = dev.getName();
                break;
            }
        }
        ((TextView) findViewById(R.id.gb_sys)).setText(prefs.height + "p · " + prefs.fps + " FPS" + (pad != null ? "   ·   🎮 " + pad : ""));
    }

    private void gbPlay(int sound) {
        if (gbSounds != null && sound != 0) {
            gbSounds.play(sound, 0.8f, 0.8f, 1, 0, 1f);
        }
    }

    // Demo covers: plain colored cards with the name, written where the box-art cache looks for them.
    private void gbDemoCover(int appId, int color, String name) {
        android.graphics.Bitmap b = android.graphics.Bitmap.createBitmap(300, 400, android.graphics.Bitmap.Config.ARGB_8888);
        android.graphics.Canvas cv = new android.graphics.Canvas(b);
        cv.drawColor(color);
        android.graphics.Paint p = new android.graphics.Paint(android.graphics.Paint.ANTI_ALIAS_FLAG);
        p.setColor(0x33FFFFFF);
        cv.drawCircle(220, 120, 140, p);
        p.setColor(0xFFFFFFFF);
        p.setTextSize(30);
        p.setFakeBoldText(true);
        int y = 300;
        for (String w : name.split(" ")) {
            cv.drawText(w, 20, y, p);
            y += 34;
        }
        java.io.File f = new java.io.File(new java.io.File(new java.io.File(getCacheDir(), "boxart"), "demo"), appId + ".png");
        f.getParentFile().mkdirs();
        try (java.io.FileOutputStream out = new java.io.FileOutputStream(f)) {
            b.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, out);
        } catch (java.io.IOException ignored) {
        }
    }

    public static class AppObject {
        public final NvApp app;
        public boolean isRunning;
        public boolean isHidden;

        public AppObject(NvApp app) {
            if (app == null) {
                throw new IllegalArgumentException("app must not be null");
            }
            this.app = app;
        }

        @Override
        public String toString() {
            return app.getAppName();
        }
    }
}

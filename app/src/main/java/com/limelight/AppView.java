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
                        finish();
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
                        finish();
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
                            finish();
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
                            finish();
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

        showHiddenApps = getIntent().getBooleanExtra(SHOW_HIDDEN_APPS_EXTRA, false);
        uuidString = getIntent().getStringExtra(UUID_EXTRA);

        SharedPreferences hiddenAppsPrefs = getSharedPreferences(HIDDEN_APPS_PREF_FILENAME, MODE_PRIVATE);
        for (String hiddenAppIdStr : hiddenAppsPrefs.getStringSet(uuidString, new HashSet<String>())) {
            hiddenAppIds.add(Integer.parseInt(hiddenAppIdStr));
        }

        String computerName = getIntent().getStringExtra(NAME_EXTRA);

        TextView label = findViewById(R.id.appListText);
        setTitle(computerName);
        label.setText(computerName);

        // Re-place the featured cover whenever the screen size changes (rotation, split screen)
        findViewById(R.id.gb_root).addOnLayoutChangeListener(new View.OnLayoutChangeListener() {
            @Override
            public void onLayoutChange(View v, int l, int t, int r, int b, int ol, int ot, int or, int ob) {
                if (r - l != or - ol || b - t != ob - ot) {
                    v.post(new Runnable() {
                        @Override
                        public void run() {
                            gbSizeHero();
                        }
                    });
                }
            }
        });
        gbStartFloating();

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
    protected void onResume() {
        super.onResume();

        // Display a decoder crash notification if we've returned after a crash
        UiHelper.showDecoderCrashDialog(this);

        inForeground = true;
        startComputerUpdates();
    }

    @Override
    protected void onPause() {
        super.onPause();

        inForeground = false;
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
        }

        menu.add(Menu.NONE, VIEW_DETAILS_ID, 4, getResources().getString(R.string.applist_menu_details));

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

    @Override
    public boolean onContextItemSelected(MenuItem item) {
        AdapterContextMenuInfo info = (AdapterContextMenuInfo) item.getMenuInfo();
        final AppObject app = (AppObject) appGridAdapter.getItem(info.position);
        switch (item.getItemId()) {
            case START_WITH_QUIT:
                // Display a confirmation dialog first
                UiHelper.displayQuitConfirmationDialog(this, new Runnable() {
                    @Override
                    public void run() {
                        ServerHelper.doStart(AppView.this, app.app, computer, managerBinder);
                    }
                }, null);
                return true;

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

            case HIDE_APP_ID:
                if (item.isChecked()) {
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
                ImageView appImageView = info.targetView.findViewById(R.id.grid_image);
                Bitmap appBits = ((BitmapDrawable)appImageView.getDrawable()).getBitmap();
                shortcutHelper.createPinnedGameShortcut(computer, app.app, appBits, new Runnable() {
                    @Override
                    public void run() {
                        Toast.makeText(AppView.this, getResources().getString(R.string.unable_to_pin_shortcut), Toast.LENGTH_LONG).show();
                    }
                });
                return true;

            default:
                return super.onContextItemSelected(item);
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
                        shortcutHelper.disableAppShortcut(computer, existingApp.app, "App removed from PC");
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
        // The list is only the invisible navigation backbone: touch goes to the visible cards
        listView.setOnTouchListener(new View.OnTouchListener() {
            @Override
            public boolean onTouch(View v, android.view.MotionEvent e) {
                return true;
            }
        });
        int[][] moves = {{R.id.gb_left, -1}, {R.id.gb_right, 1}, {R.id.gb_prev, -1}, {R.id.gb_next1, 1}, {R.id.gb_next2, 2}};
        for (final int[] m : moves) {
            findViewById(m[0]).setOnClickListener(new View.OnClickListener() {
                @Override
                public void onClick(View v) {
                    if (appGridAdapter.getCount() > 1) {
                        gbSelect(gbWrap(listView.getCheckedItemPosition() + m[1]));
                        listView.setSelection(listView.getCheckedItemPosition());
                    }
                }
            });
        }
        findViewById(R.id.gb_hero).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                findViewById(R.id.gb_play).performClick();
            }
        });
        findViewById(R.id.gb_hero).setOnLongClickListener(new View.OnLongClickListener() {
            @Override
            public boolean onLongClick(View v) {
                int pos = listView.getCheckedItemPosition();
                View c = listView.getChildAt(pos - listView.getFirstVisiblePosition());
                if (c != null) {
                    openContextMenu(c);
                }
                return true;
            }
        });
        findViewById(R.id.gb_play).setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                int pos = listView.getCheckedItemPosition();
                if (pos != AbsListView.INVALID_POSITION && pos < appGridAdapter.getCount()) {
                    listView.performItemClick(listView.getChildAt(pos - listView.getFirstVisiblePosition()), pos, pos);
                }
            }
        });
        listView.setOnItemClickListener(new OnItemClickListener() {
            @Override
            public void onItemClick(AdapterView<?> arg0, View arg1, int pos,
                                    long id) {
                AppObject app = (AppObject) appGridAdapter.getItem(pos);

                // PRO2SIR: like a console, the first tap selects (game grows), the second one opens
                if (listView.getCheckedItemPosition() != pos) {
                    gbSelect(pos);
                    return;
                }

                // Only open the context menu if something is running, otherwise start it
                if (lastRunningAppId != 0) {
                    openContextMenu(arg1);
                } else {
                    gbPlay(gbLaunchSound);
                    if (!gbDemo) {
                        ServerHelper.doStart(AppView.this, app.app, computer, managerBinder);
                    }
                }
            }
        });
        // Controller/keyboard navigation moves the selection: keep the zoom and title in sync
        listView.setOnItemSelectedListener(new AdapterView.OnItemSelectedListener() {
            @Override
            public void onItemSelected(AdapterView<?> parent, View view, int pos, long id) {
                if (listView.getCheckedItemPosition() != pos) {
                    gbSelect(pos);
                }
            }

            @Override
            public void onNothingSelected(AdapterView<?> parent) {}
        });
        appGridAdapter.registerDataSetObserver(new android.database.DataSetObserver() {
            @Override
            public void onChanged() {
                int checked = listView.getCheckedItemPosition();
                gbFitStrip();
                if (appGridAdapter.getCount() > 0 && (checked == AbsListView.INVALID_POSITION || checked >= appGridAdapter.getCount())) {
                    listView.setItemChecked(0, true);
                }
                gbShowSelected(false);
            }
        });
        if (appGridAdapter.getCount() > 0 && listView.getCheckedItemPosition() == AbsListView.INVALID_POSITION) {
            listView.setItemChecked(0, true); // games already loaded before the list existed
            gbShowSelected(false);
        }
        UiHelper.applyStatusBarPadding(listView);
        registerForContextMenu(listView);
        listView.requestFocus();
    }

    // --- PRO2SIR console-style selection, sounds and demo mode ---
    private AbsListView gbList;
    private android.media.SoundPool gbSounds;
    private int gbMoveSound, gbLaunchSound;
    private boolean gbDemo;

    private int gbBg = 0xFF1A1A1A;
    private android.animation.ValueAnimator gbBgAnim;
    private final android.graphics.ColorMatrixColorFilter gbGray;
    {
        android.graphics.ColorMatrix m = new android.graphics.ColorMatrix();
        m.setSaturation(0);
        gbGray = new android.graphics.ColorMatrixColorFilter(m);
    }

    private static final int GB_STRIP_DP = 150;

    private int gbDp(float dp) {
        return Math.round(dp * getResources().getDisplayMetrics().density);
    }

    private void gbSelect(int pos) {
        gbList.setItemChecked(pos, true);
        gbPlay(gbMoveSound);
        gbShowSelected(true);
    }

    // One row of covers: as many columns as games, as wide as needed (the scroll view scrolls it).
    private void gbFitStrip() {
        if (!(gbList instanceof android.widget.GridView)) {
            return;
        }
        android.widget.GridView g = (android.widget.GridView) gbList;
        int n = Math.max(1, appGridAdapter.getCount());
        g.setNumColumns(n);
        android.view.ViewGroup.LayoutParams lp = g.getLayoutParams();
        int w = n * gbDp(96) + (n - 1) * gbDp(4) + gbDp(32);
        int h = gbDp(GB_STRIP_DP); // one row, with room for the zoomed selection
        if (lp != null && (lp.width != w || lp.height != h)) {
            lp.width = w;
            lp.height = h;
            g.setLayoutParams(lp);
        }
    }

    // Place the featured cover between the top bar and the bottom cards, from the real size of the screen.
    private void gbSizeHero() {
        final View root = findViewById(R.id.gb_root);
        if (root.getHeight() == 0) {
            root.post(new Runnable() {
                @Override
                public void run() {
                    if (root.getHeight() > 0) {
                        gbSizeHero();
                    }
                }
            });
            return;
        }
        // Inside the system bars (the root fits system windows, so its padding is the bars)
        int W = root.getWidth() - root.getPaddingLeft() - root.getPaddingRight();
        int H = root.getHeight() - root.getPaddingTop() - root.getPaddingBottom();
        boolean land = W > H;
        int top = land ? gbDp(56) : gbDp(250);           // portrait: the text block sits above the cover
        int bottom = gbDp(96);
        int h = (int) ((H - top - bottom) * (land ? 0.84f : 0.62f));
        int w = h * 3 / 4;
        int heroTop = top + (H - top - bottom - h) / 2;

        android.widget.FrameLayout.LayoutParams lp = (android.widget.FrameLayout.LayoutParams) findViewById(R.id.gb_hero).getLayoutParams();
        lp.gravity = android.view.Gravity.TOP | android.view.Gravity.CENTER_HORIZONTAL;
        lp.width = w;
        lp.height = h;
        lp.topMargin = heroTop;
        findViewById(R.id.gb_hero).setLayoutParams(lp);

        android.widget.FrameLayout.LayoutParams glp = (android.widget.FrameLayout.LayoutParams) findViewById(R.id.gb_glow).getLayoutParams();
        glp.gravity = android.view.Gravity.TOP | android.view.Gravity.CENTER_HORIZONTAL;
        glp.width = (int) (w * 1.9f);
        glp.height = (int) (w * 0.42f);
        glp.topMargin = heroTop + h - glp.height / 2;     // the cover stands in the middle of the ring
        findViewById(R.id.gb_glow).setLayoutParams(glp);

        android.widget.FrameLayout.LayoutParams rlp = (android.widget.FrameLayout.LayoutParams) findViewById(R.id.gb_reflect).getLayoutParams();
        rlp.gravity = android.view.Gravity.TOP | android.view.Gravity.CENTER_HORIZONTAL;
        rlp.width = w;
        rlp.height = h / 3;
        rlp.topMargin = heroTop + h + gbDp(4);
        findViewById(R.id.gb_reflect).setLayoutParams(rlp);

        android.widget.FrameLayout.LayoutParams wlp = (android.widget.FrameLayout.LayoutParams) findViewById(R.id.gb_watermark).getLayoutParams();
        wlp.gravity = android.view.Gravity.TOP | android.view.Gravity.CENTER_HORIZONTAL;
        wlp.topMargin = heroTop + h / 2 - gbDp(80);
        findViewById(R.id.gb_watermark).setLayoutParams(wlp);

        View info = findViewById(R.id.gb_info);
        android.widget.FrameLayout.LayoutParams ilp = (android.widget.FrameLayout.LayoutParams) info.getLayoutParams();
        ilp.gravity = land ? (android.view.Gravity.START | android.view.Gravity.CENTER_VERTICAL) : (android.view.Gravity.START | android.view.Gravity.TOP);
        ilp.topMargin = land ? 0 : gbDp(70);
        ilp.bottomMargin = land ? gbDp(40) : 0;
        info.setLayoutParams(ilp);
        ((TextView) findViewById(R.id.gb_selTitle)).setMaxWidth(land ? (W - w) / 2 - gbDp(48) : W - gbDp(72));
        findViewById(R.id.gb_next).setVisibility(land ? View.VISIBLE : View.GONE);
        findViewById(R.id.gb_stats).setVisibility(land ? View.VISIBLE : View.GONE);
    }

    private android.graphics.Bitmap gbCoverOf(int pos) {
        View c = gbList == null ? null : gbList.getChildAt(pos - gbList.getFirstVisiblePosition());
        ImageView iv = c == null ? null : (ImageView) c.findViewById(R.id.grid_image);
        android.graphics.drawable.Drawable d = iv == null ? null : iv.getDrawable();
        return d instanceof android.graphics.drawable.BitmapDrawable ? ((android.graphics.drawable.BitmapDrawable) d).getBitmap() : null;
    }

    private int gbWrap(int pos) {
        int n = appGridAdapter.getCount();
        return n == 0 ? 0 : ((pos % n) + n) % n;
    }

    // Side cards, counters and the info cards (stream quality, controller)
    private void gbShowNeighbors(int pos) {
        int n = appGridAdapter.getCount();
        ((TextView) findViewById(R.id.gb_count)).setText(n + (n == 1 ? " jogo" : " jogos"));
        ((TextView) findViewById(R.id.gb_label)).setText("[ jogo " + (pos + 1) + " de " + n + " ]");
        AppObject app = (AppObject) appGridAdapter.getItem(pos);
        ((TextView) findViewById(R.id.gb_desc)).setText(app.isRunning
                ? "Em execução no PC. Toque em Jogar para voltar à partida."
                : "Pronto para jogar no seu PC. Toque em Jogar ou aperte Ⓐ no controle.");
        int[][] slots = {{R.id.gb_next1_img, 1}, {R.id.gb_next2_img, 2}, {R.id.gb_prev_img, -1}};
        for (int[] s : slots) {
            android.graphics.Bitmap b = n > 1 ? gbCoverOf(gbWrap(pos + s[1])) : null;
            ((ImageView) findViewById(s[0])).setImageBitmap(b);
        }
        findViewById(R.id.gb_next2).setVisibility(n > 2 ? View.VISIBLE : View.INVISIBLE);
        findViewById(R.id.gb_next1).setVisibility(n > 1 ? View.VISIBLE : View.INVISIBLE);
        findViewById(R.id.gb_prev).setVisibility(n > 1 ? View.VISIBLE : View.INVISIBLE);
        if (n > 1) {
            ((TextView) findViewById(R.id.gb_prev_name)).setText(((AppObject) appGridAdapter.getItem(gbWrap(pos - 1))).app.getAppName());
        }
        PreferenceConfiguration prefs = PreferenceConfiguration.readPreferences(this);
        ((TextView) findViewById(R.id.gb_stat1)).setText(prefs.height + "p · " + prefs.fps);
        String pad = "Toque";
        for (int id : android.view.InputDevice.getDeviceIds()) {
            android.view.InputDevice dev = android.view.InputDevice.getDevice(id);
            if (dev != null && (dev.getSources() & android.view.InputDevice.SOURCE_GAMEPAD) == android.view.InputDevice.SOURCE_GAMEPAD) {
                pad = dev.getName();
                break;
            }
        }
        ((TextView) findViewById(R.id.gb_stat2)).setText(pad);
    }

    private void gbShowSelected(boolean animate) {
        gbShowSelected(animate, 0);
    }

    private void gbShowSelected(final boolean animate, final int attempt) {
        if (gbList == null) {
            return;
        }
        final int pos = gbList.getCheckedItemPosition();
        if (pos == AbsListView.INVALID_POSITION || pos >= appGridAdapter.getCount()) {
            return;
        }
        String name = ((AppObject) appGridAdapter.getItem(pos)).app.getAppName();
        ((TextView) findViewById(R.id.gb_selTitle)).setText(name);
        ((TextView) findViewById(R.id.gb_watermark)).setText(name);
        gbShowNeighbors(pos);
        gbList.postDelayed(new Runnable() { // neighbor covers may still be loading
            @Override
            public void run() {
                if (gbList.getCheckedItemPosition() == pos) {
                    gbShowNeighbors(pos);
                }
            }
        }, 1500);

        // Others in black and white, the selected one in color
        for (int i = 0; i < gbList.getChildCount(); i++) {
            View c = gbList.getChildAt(i);
            boolean sel = gbList.getFirstVisiblePosition() + i == pos;
            ImageView iv = c.findViewById(R.id.grid_image);
            iv.setColorFilter(sel ? null : gbGray);
            c.setAlpha(sel ? 1f : 0.55f);
        }

        View child = gbList.getChildAt(pos - gbList.getFirstVisiblePosition());
        ImageView src = child == null ? null : (ImageView) child.findViewById(R.id.grid_image);
        android.graphics.drawable.Drawable d = src == null ? null : src.getDrawable();
        if (!(d instanceof android.graphics.drawable.BitmapDrawable) || src.getVisibility() != View.VISIBLE) {
            // Cover still loading: try again shortly
            if (attempt < 20) {
                gbList.postDelayed(new Runnable() {
                    @Override
                    public void run() {
                        gbShowSelected(false, attempt + 1);
                    }
                }, 250);
            }
            return;
        }
        final android.graphics.Bitmap bmp = ((android.graphics.drawable.BitmapDrawable) d).getBitmap();

        if (child != null) {
            final View c = child;
            final android.widget.HorizontalScrollView strip = findViewById(R.id.gb_strip);
            strip.post(new Runnable() {
                @Override
                public void run() {
                    strip.smoothScrollTo(c.getLeft() + c.getWidth() / 2 - strip.getWidth() / 2, 0);
                }
            });
        }

        final ImageView hero = findViewById(R.id.gb_hero);
        if (animate) {
            hero.animate().alpha(0f).translationX(-gbDp(30)).setDuration(110).withEndAction(new Runnable() {
                @Override
                public void run() {
                    hero.setImageBitmap(bmp);
                    hero.setTranslationX(gbDp(30));
                    hero.animate().alpha(1f).translationX(0).setDuration(240)
                            .setInterpolator(new android.view.animation.DecelerateInterpolator()).start();
                }
            }).start();
        } else {
            hero.setImageBitmap(bmp);
        }

        // Background and glow take the cover's main color
        // Covers can be HARDWARE bitmaps, whose pixels can't be read: average a small software copy
        android.graphics.Bitmap soft = Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && bmp.getConfig() == android.graphics.Bitmap.Config.HARDWARE
                ? bmp.copy(android.graphics.Bitmap.Config.ARGB_8888, false) : bmp;
        int avg = android.graphics.Bitmap.createScaledBitmap(soft, 1, 1, true).getPixel(0, 0);
        float[] hsv = new float[3];
        android.graphics.Color.colorToHSV(avg, hsv);
        hsv[1] = Math.min(1f, hsv[1] * 1.3f);
        float[] glowHsv = {hsv[0], hsv[1], 0.9f};
        hsv[2] = Math.max(0.28f, Math.min(hsv[2], 0.48f));
        final int target = android.graphics.Color.HSVToColor(hsv);
        final View root = findViewById(R.id.gb_root);
        if (gbBgAnim != null) {
            gbBgAnim.cancel();
        }
        // Radial background: the game's color glows in the middle and fades to near black at the edges
        gbBgAnim = android.animation.ValueAnimator.ofObject(new android.animation.ArgbEvaluator(), gbBg, target);
        gbBgAnim.setDuration(animate ? 400 : 0);
        gbBgAnim.addUpdateListener(new android.animation.ValueAnimator.AnimatorUpdateListener() {
            @Override
            public void onAnimationUpdate(android.animation.ValueAnimator a) {
                gbBg = (int) a.getAnimatedValue();
                android.graphics.drawable.GradientDrawable bg = new android.graphics.drawable.GradientDrawable();
                bg.setGradientType(android.graphics.drawable.GradientDrawable.RADIAL_GRADIENT);
                bg.setGradientCenter(0.5f, 0.45f);
                bg.setGradientRadius(Math.max(root.getWidth(), root.getHeight()) * 0.75f);
                bg.setColors(new int[]{gbBg, 0xFF0B0B0D});
                root.setBackground(bg);
            }
        });
        gbBgAnim.start();
        ((GbBaseView) findViewById(R.id.gb_glow)).setColor(android.graphics.Color.HSVToColor(glowHsv));
        ((ImageView) findViewById(R.id.gb_reflect)).setImageBitmap(gbReflection(soft));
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

    // Mirror of the cover's lower part fading into the floor
    private android.graphics.Bitmap gbReflection(android.graphics.Bitmap src) {
        int w = Math.min(src.getWidth(), 300), h = w * src.getHeight() / src.getWidth();
        android.graphics.Bitmap small = android.graphics.Bitmap.createScaledBitmap(src, w, h, true);
        int rh = h / 3;
        android.graphics.Bitmap out = android.graphics.Bitmap.createBitmap(w, rh, android.graphics.Bitmap.Config.ARGB_8888);
        android.graphics.Canvas c = new android.graphics.Canvas(out);
        android.graphics.Matrix m = new android.graphics.Matrix();
        m.preScale(1, -1);
        m.postTranslate(0, h);
        c.drawBitmap(small, m, null);
        android.graphics.Paint fade = new android.graphics.Paint();
        fade.setShader(new android.graphics.LinearGradient(0, 0, 0, rh, 0xFFFFFFFF, 0x00FFFFFF, android.graphics.Shader.TileMode.CLAMP));
        fade.setXfermode(new android.graphics.PorterDuffXfermode(android.graphics.PorterDuff.Mode.DST_IN));
        c.drawRect(0, 0, w, rh, fade);
        return out;
    }

    private void gbStartFloating() {
        android.animation.ObjectAnimator f = android.animation.ObjectAnimator.ofFloat(findViewById(R.id.gb_hero), "translationY", -gbDp(6), gbDp(6));
        f.setDuration(2600);
        f.setRepeatCount(android.animation.ValueAnimator.INFINITE);
        f.setRepeatMode(android.animation.ValueAnimator.REVERSE);
        f.setInterpolator(new android.view.animation.AccelerateDecelerateInterpolator());
        f.start();
    }

    private void gbPlay(int sound) {
        if (gbSounds != null && sound != 0) {
            gbSounds.play(sound, 1f, 1f, 1, 0, 1f);
        }
    }

    @Override
    public boolean onKeyDown(int keyCode, android.view.KeyEvent event) {
        // Y on the controller opens the game's options (same menu as a long press)
        if (keyCode == android.view.KeyEvent.KEYCODE_BUTTON_Y && gbList != null && gbList.getSelectedView() != null) {
            openContextMenu(gbList.getSelectedView());
            return true;
        }
        return super.onKeyDown(keyCode, event);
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

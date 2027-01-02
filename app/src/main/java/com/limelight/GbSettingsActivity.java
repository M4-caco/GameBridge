package com.limelight;

import android.app.Activity;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.StateListDrawable;
import android.os.Bundle;
import android.preference.PreferenceManager;
import android.text.SpannableString;
import android.text.style.ForegroundColorSpan;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import com.limelight.preferences.PreferenceConfiguration;
import com.limelight.preferences.StreamSettings;
import com.limelight.utils.UiHelper;

/**
 * PRO2SIR settings: the same 6 groups as the Link (Imagem e internet, Som, Controles e toque, Durante o jogo, Este PC,
 * Sobre), one line each with what it is set to now. A line opens its group: a list of lines, with on/off switches and
 * choices. Works with the controller: the D-pad moves, A picks, B goes back. "Este PC" talks to the PC and changes there.
 * Moonlight's advanced options are only a "Diagnóstico" line in Sobre, shown after holding the version.
 */
public class GbSettingsActivity extends Activity {
    // Moonlight preference keys (see PreferenceConfiguration)
    private static final String RES = "list_resolution", FPS = "list_fps", BITRATE = "seekbar_bitrate_kbps",
            PACING = "frame_pacing", STRETCH = "checkbox_stretch_video", AUDIO = "list_audio_config", DEADZONE = "seekbar_deadzone",
            FLIP = "checkbox_flip_face_buttons", VIBRATE = "checkbox_vibrate_fallback", MULTI = "checkbox_multi_controller";
    static final String SHOW_HIDDEN = "gb_show_hidden";
    // the real controller's dead zone, the same list as the Link's (7 is Moonlight's default here)
    static final String[] DEADZONES = {"0", "5", "7", "10", "15", "20"}, DEADZONE_LABEL = {"Nenhuma", "5%", "7%", "10%", "15%", "20%"};
    // The on-screen controller's own preferences (read by GbTouchPad): mode auto|always|off, size s|m|l, alpha 30..80 (int, %)
    static final String PAD_MODE = "gb_touchpad_mode", PAD_SIZE = "gb_touchpad_size", PAD_ALPHA = "gb_touchpad_alpha",
            PAD_GUIDE = GbTouchPad.GUIDE;
    static final String[] PAD_MODES = {"auto", "always", "off"}, PAD_MODE_LABEL = {"Automático", "Sempre", "Desligado"};
    static final String[] PAD_SIZES = {"s", "m", "l"}, PAD_SIZE_LABEL = {"Pequeno", "Médio", "Grande"};
    // the preference is how much the pieces show (opacity, %); the label says how see-through they are, as on the Link
    static final String[] PAD_ALPHAS = {"80", "60", "45", "30"}, PAD_ALPHA_LABEL = {"Pouca", "Média", "Muita", "Máxima"};

    static final int IMAGE = 0, SOUND = 1, PAD = 2, PLAY = 3, PC = 4, ABOUT = 5;
    private static final String[] NAMES = {"Imagem e internet", "Som", "Controles e toque", "Durante o jogo", "Este PC", "Sobre"};
    private static final String TESTER = "Testar controle";
    private static final int[] ICONS = {R.drawable.gb_i_image, R.drawable.gb_i_sound, R.drawable.gb_i_pad, R.drawable.gb_i_bar,
            R.drawable.gb_i_monitor, R.drawable.gb_i_about};
    private static final String AWAY_PAGE = "gb_away"; // extra: open straight on "Este PC" (where "Fora de casa" is)
    private static final String GROUP = "gb_group"; // extra: open straight on this group (B then leaves)
    static final String REMOTE_ADDR = "gb_remote_addr"; // typed address of the home PC for playing away from home
    private static final String PC_UUID = "gb_pc_uuid", PC_HOST = "gb_pc_host"; // extras: the PC whose lines these are

    private SharedPreferences prefs;
    private LinearLayout grid, content;
    private ScrollView page;
    private TextView where;
    private final View[] tiles = new View[NAMES.length];
    private View tester; // above the groups: what people look for first
    private int current = -1; // the group that is open; -1 = the list of groups
    private boolean diagnostics; // the "Diagnóstico" line shows (after holding the version)
    private volatile boolean asking; // the PC is being asked, or told, something
    private org.json.JSONObject pc; // what PRO2SIR on the PC says; null = it doesn't answer
    private String pcUrl, pcToken; // that PC; null = none was given (no PC online, or more than one)
    private float dp;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        prefs = PreferenceManager.getDefaultSharedPreferences(this);
        dp = getResources().getDisplayMetrics().density;
        UiHelper.gbImmersive(this);
        String uuid = getIntent().getStringExtra(PC_UUID);
        if (uuid != null) {
            pcUrl = GbHud.url(prefs, getIntent().getStringExtra(PC_HOST), uuid);
            pcToken = GbHud.token(prefs, uuid);
        }

        FrameLayout root = new FrameLayout(this);
        root.setBackgroundResource(R.drawable.gb_home_bg);
        LinearLayout all = new LinearLayout(this);
        all.setPadding(px(36), px(16), px(36), px(18));
        all.setOrientation(LinearLayout.VERTICAL);
        root.addView(all);

        LinearLayout top = new LinearLayout(this);
        top.setGravity(Gravity.CENTER_VERTICAL);
        TextView back = text("‹  Voltar", 15, true, GbSheet.TEXT); // the same as B / the system's back, for touch
        back.setGravity(Gravity.CENTER);
        back.setMinHeight(px(48));
        back.setPadding(px(14), 0, px(18), 0);
        GradientDrawable backBg = new GradientDrawable();
        backBg.setColor(0x33FFFFFF);
        backBg.setCornerRadius(px(100));
        back.setBackground(backBg);
        back.setOnClickListener(v -> onBackPressed());
        LinearLayout.LayoutParams backLp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, px(48));
        backLp.rightMargin = px(16);
        top.addView(back, backLp);
        SpannableString brand = new SpannableString("PRO2SIR");
        brand.setSpan(new ForegroundColorSpan(GbSheet.ORANGE), 3, 4, 0);
        TextView b = text("", 18, false, GbSheet.TEXT);
        b.setText(brand);
        b.setTypeface(androidx.core.content.res.ResourcesCompat.getFont(this, R.font.audiowide));
        top.addView(b);
        where = text("", 18, true, GbSheet.DIM);
        top.addView(where);
        top.addView(new View(this), new LinearLayout.LayoutParams(0, 1, 1));
        if (GbTouchPad.anyPad()) top.addView(text("A  Escolher      B  Voltar", 12, true, GbSheet.DIM)); // only with a controller
        all.addView(top);

        FrameLayout body = new FrameLayout(this);
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1);
        blp.topMargin = px(14);
        all.addView(body, blp);

        // the 6 groups: one line each, in one sheet (no grid of tiles)
        ScrollView list = new ScrollView(this);
        list.setVerticalScrollBarEnabled(false);
        grid = new LinearLayout(this);
        grid.setOrientation(LinearLayout.VERTICAL);
        grid.setPadding(px(10), px(8), px(10), px(8));
        grid.setBackground(glass(px(20)));
        list.addView(grid);
        body.addView(list);
        grid.addView(tester = tile(R.drawable.gb_i_pad, TESTER, this::test), new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        for (int i = 0; i < NAMES.length; i++) {
            final int idx = i;
            tiles[i] = tile(ICONS[i], NAMES[i], () -> show(idx));
            grid.addView(tiles[i], new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));
        }

        page = new ScrollView(this);
        page.setVerticalScrollBarEnabled(false);
        page.setBackground(glass(px(20)));
        content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(px(24), px(6), px(24), px(24));
        page.addView(content);
        body.addView(page);

        setContentView(root);
        show(getIntent().getBooleanExtra(AWAY_PAGE, false) ? PC : getIntent().getIntExtra(GROUP, -1));
    }

    static Intent away(Activity from, com.limelight.nvstream.http.ComputerDetails pc) {
        return open(from, pc).putExtra(AWAY_PAGE, true);
    }

    /** The settings, with "Este PC" talking to this PC (null: it says it wasn't found). */
    static Intent open(Activity from, com.limelight.nvstream.http.ComputerDetails pc) {
        Intent i = new Intent(from, GbSettingsActivity.class);
        if (pc != null && pc.uuid != null && pc.activeAddress != null)
            i.putExtra(PC_UUID, pc.uuid).putExtra(PC_HOST, pc.activeAddress.address);
        return i;
    }

    /** Straight on one group (-1: the list of groups, from the game menu's "Mais…"); B shows the groups, and B again goes back. */
    static Intent group(android.content.Context from, String pcUuid, String pcHost, int group) {
        Intent i = new Intent(from, GbSettingsActivity.class).putExtra(GROUP, group);
        if (pcUuid != null && pcHost != null) i.putExtra(PC_UUID, pcUuid).putExtra(PC_HOST, pcHost);
        return i;
    }

    private org.json.JSONObject askPcNow() {
        return pcUrl == null || pcToken == null ? null : GbHud.fetch(pcUrl, pcToken);
    }

    private final Runnable askPc = new Runnable() {
        @Override
        public void run() {
            if (!asking) {
                asking = true;
                new Thread(() -> {
                    org.json.JSONObject m = askPcNow();
                    runOnUiThread(() -> {
                        asking = false;
                        boolean found = (m == null) != (pc == null);
                        pc = m;
                        if ((current == PC || current == ABOUT) && found) show(current); // the PC's lines appear (or go) as it answers
                        else values();
                    });
                }).start();
            }
            grid.postDelayed(this, 3000);
        }
    };

    @Override
    protected void onPause() {
        super.onPause();
        grid.removeCallbacks(askPc);
    }

    @Override
    public void onBackPressed() {
        if (current < 0 || getIntent().getBooleanExtra(AWAY_PAGE, false)) super.onBackPressed();
        else show(-1);
    }

    private void test() {
        startActivity(new Intent(this, GbPadsActivity.class));
    }

    private static String padName() {
        android.view.InputDevice d = GbPadsActivity.first();
        return d == null ? "Nenhum controle" : d.getName();
    }

    // A group's line: icon, name, what it is set to now, and an arrow.
    private View tile(int picture, String label, Runnable run) {
        LinearLayout t = new LinearLayout(this);
        t.setGravity(Gravity.CENTER_VERTICAL);
        t.setPadding(px(14), px(13), px(14), px(13));
        t.setFocusable(true);
        t.setBackground(rowBg());
        android.widget.ImageView icon = new android.widget.ImageView(this);
        icon.setImageResource(picture);
        icon.setColorFilter(GbSheet.ORANGE);
        t.addView(icon, new LinearLayout.LayoutParams(px(24), px(24)));
        TextView name = text(label, 16, true, GbSheet.TEXT);
        name.setPadding(px(14), 0, px(12), 0);
        t.addView(name, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        TextView value = text("", 13, false, GbSheet.DIM);
        value.setSingleLine(true);
        value.setEllipsize(android.text.TextUtils.TruncateAt.END);
        value.setMaxWidth(px(320));
        t.addView(value);
        t.addView(text("  ›", 18, true, GbSheet.DIM));
        t.setTag(value);
        t.setOnClickListener(v -> run.run());
        return t;
    }

    private void tellPc(String what) {
        if (pc == null) {
            Toast.makeText(this, "O PC não respondeu. Ele precisa estar ligado, com o PRO2SIR aberto e atualizado.", Toast.LENGTH_LONG).show();
            return;
        }
        final boolean on = !pc.optBoolean(what);
        try {
            pc.put(what, on); // shows at once; comes back if the PC refuses
        } catch (org.json.JSONException ignored) {
        }
        asking = true;
        new Thread(() -> {
            boolean ok = GbHud.set(pcUrl, pcToken, what, on);
            org.json.JSONObject m = askPcNow();
            runOnUiThread(() -> {
                asking = false;
                pc = m;
                if (current == PC) show(PC);
                if (!ok && !isFinishing()) Toast.makeText(this, "O PC não aceitou a mudança. Tente de novo.", Toast.LENGTH_LONG).show();
            });
        }).start();
    }

    static String resLabel(String res) {
        return res.equals("1280x720") ? "720p" : res.equals("1920x1080") ? "1080p" : res;
    }

    private String qualityLabel() {
        int qi = java.util.Arrays.asList(Game.GB_Q).indexOf(prefs.getString(Game.GB_QUALITY, "auto"));
        return GbProfiles.Q_LABEL[Math.max(0, qi) + 1];
    }

    static String padMode(SharedPreferences p) {
        int i = java.util.Arrays.asList(PAD_MODES).indexOf(p.getString(PAD_MODE, "auto"));
        return PAD_MODE_LABEL[Math.max(0, i)];
    }

    private void values() {
        String audio = prefs.getString(AUDIO, "2");
        String[] v = {
                resLabel(prefs.getString(RES, "1920x1080")) + " · " + prefs.getString(FPS, "120") + " FPS · " + qualityLabel(),
                audio.equals("71") ? "7.1" : audio.equals("51") ? "5.1" : "Estéreo",
                (prefs.getString(Game.GB_TOUCH, "direct").equals("trackpad") ? "Toque: touchpad" : "Toque: direto") + " · Controle na tela: " + padMode(prefs),
                "Barra " + (prefs.getBoolean(GbHud.ON, true) ? "ligada" : "desligada"),
                pc == null ? "PC não encontrado" : (pc.optBoolean("keep") ? "Monitor ligado" : "Monitor desliga no jogo")
                        + " · Luzes " + (pc.optBoolean("night") ? "apagam" : "acesas"),
                "Versão " + GbUpdater.currentBuild()};
        ((TextView) tester.getTag()).setText(padName());
        tester.setContentDescription(TESTER + ": " + padName());
        for (int i = 0; i < v.length; i++) {
            ((TextView) tiles[i].getTag()).setText(v[i]);
            tiles[i].setContentDescription(NAMES[i] + ": " + v[i]);
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (current >= 0) show(current); // values may have changed in Diagnóstico
        else values();
        askPc.run();
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) UiHelper.gbImmersive(this);
    }

    static int padAlpha(SharedPreferences prefs) {
        try {
            return prefs.getInt(PAD_ALPHA, 60);
        } catch (ClassCastException e) {
            return 60;
        }
    }

    private void show(int idx) {
        int from = current;
        current = idx;
        where.setText("   " + (idx < 0 ? "Configurações" : NAMES[idx]));
        ((View) grid.getParent()).setVisibility(idx < 0 ? View.VISIBLE : View.GONE);
        page.setVisibility(idx < 0 ? View.GONE : View.VISIBLE);
        if (idx < 0) {
            values();
            View line = tiles[Math.max(0, from)];
            line.post(line::requestFocus); // before the first layout Android gives the focus to "Voltar"
            return;
        }
        content.removeAllViews();
        switch (idx) {
            case IMAGE: {
                String q = prefs.getString(Game.GB_QUALITY, "auto");
                choice("Qualidade", "Quanto de dados a imagem usa. Automática: a melhor no Wi-Fi e leve no 4G/5G. Leve: menos travadas e menos atraso em conexão fraca, imagem um pouco menos nítida.",
                        new String[]{"Automática", "Alta", "Média", "Leve"}, Game.GB_Q, java.util.Arrays.asList(Game.GB_Q).indexOf(q),
                        v -> { prefs.edit().putString(Game.GB_QUALITY, v).apply(); show(IMAGE); });
                if (q.equals("auto")) toggle("Ajuste automático", "Baixa a qualidade sozinho se a rede piorar, e sobe de novo quando melhora.",
                        prefs.getBoolean(Game.GB_ADAPT, true), on -> prefs.edit().putBoolean(Game.GB_ADAPT, on).apply());
                String res = prefs.getString(RES, "1920x1080");
                choice("Resolução", "Quantos pontos a imagem tem. 1080p é mais nítida e usa mais Wi-Fi; 720p ajuda se travar.",
                        new String[]{"720p", "1080p"}, new String[]{"1280x720", "1920x1080"}, java.util.Arrays.asList("1280x720", "1920x1080").indexOf(res),
                        v -> { applyVideo(prefs, v, null); show(IMAGE); });
                String fps = prefs.getString(FPS, "120");
                choice("FPS", "Quantas imagens por segundo. 120 FPS aproveita a tela do seu celular; pede Wi-Fi 5 GHz e um PC que rode o jogo a 120. 30 FPS gasta menos internet.",
                        new String[]{"30", "60", "90", "120"}, Game.GB_FPS, java.util.Arrays.asList(Game.GB_FPS).indexOf(fps),
                        v -> { applyVideo(prefs, null, v); show(IMAGE); });
                int rec = PreferenceConfiguration.getDefaultBitrate(res, fps), kbps = prefs.getInt(BITRATE, rec);
                String[] rates = {String.valueOf(rec), "10000", "20000", "40000", "80000"};
                choice("Taxa de dados", "O máximo de internet que a imagem usa (antes da Qualidade). Recomendada: a certa para a resolução e os FPS.",
                        new String[]{"Recomendada (" + rec / 1000 + ")", "10 Mbps", "20 Mbps", "40 Mbps", "80 Mbps"}, rates, java.util.Arrays.asList(rates).indexOf(String.valueOf(kbps)),
                        v -> prefs.edit().putInt(BITRATE, Integer.parseInt(v)).apply());
                String pacing = prefs.getString(PACING, "latency");
                choice("Modo", "Menor atraso: o controle responde mais rápido, pode ter pequenas travadas. Mais suave: imagem sem engasgos, com um pouco mais de atraso.",
                        new String[]{"Menor atraso", "Equilibrado", "Mais suave"}, new String[]{"latency", "balanced", "smoothness"},
                        java.util.Arrays.asList("latency", "balanced", "smoothness").indexOf(pacing), v -> prefs.edit().putString(PACING, v).apply());
                choice("Formato", "16:9: a imagem inteira, com faixas pretas nos lados. Tela inteira: estica para ocupar a tela toda.",
                        new String[]{"16:9", "Tela inteira"}, new String[]{"0", "1"}, prefs.getBoolean(STRETCH, false) ? 1 : 0,
                        v -> prefs.edit().putBoolean(STRETCH, v.equals("1")).apply());
                note("Vale a partir do próximo jogo que você abrir. Durante o jogo, o menu do jogo (o botão PRO2SIR da tela, Voltar, Guide ou segure Select) muda a Qualidade na hora. Um jogo com perfil próprio (Y no jogo → Perfil deste jogo) usa o perfil no lugar destas.");
                break;
            }
            case SOUND: {
                String audio = prefs.getString(AUDIO, "2");
                choice("Som", "Estéreo serve para quase tudo. 5.1 e 7.1 só ajudam com fone ou caixa de som que tenha esses canais.",
                        new String[]{"Estéreo", "5.1", "7.1"}, new String[]{"2", "51", "71"}, java.util.Arrays.asList("2", "51", "71").indexOf(audio),
                        v -> prefs.edit().putString(AUDIO, v).apply());
                note("O som toca só no celular. Para deixar o celular mudo durante o jogo, use Som no menu do jogo.");
                break;
            }
            case PAD: {
                String touch = prefs.getString(Game.GB_TOUCH, "direct");
                choice("Toque na tela", "Direto: o PC clica onde você toca (toque longo = botão direito). Touchpad: o dedo move a setinha, como no notebook.",
                        new String[]{"Direto", "Touchpad"}, new String[]{"direct", "trackpad"}, touch.equals("trackpad") ? 1 : 0,
                        v -> prefs.edit().putString(Game.GB_TOUCH, v).apply());
                info("Teclado", "Toque com 3 dedos");
                section("Controle na tela");
                choice("Mostrar", "Automático: aparece quando não há controle ligado e some quando você liga um. O botão PRO2SIR, embaixo no meio, abre o menu do jogo (também com o controle na tela desligado), e lá isto também muda.",
                        PAD_MODE_LABEL, PAD_MODES, java.util.Arrays.asList(PAD_MODES).indexOf(prefs.getString(PAD_MODE, "auto")),
                        v -> prefs.edit().putString(PAD_MODE, v).apply());
                choice("Tamanho", null, PAD_SIZE_LABEL, PAD_SIZES,
                        java.util.Arrays.asList(PAD_SIZES).indexOf(prefs.getString(PAD_SIZE, "m")), v -> prefs.edit().putString(PAD_SIZE, v).apply());
                choice("Transparência", "Quanto dá para ver o jogo através do controle.", PAD_ALPHA_LABEL, PAD_ALPHAS,
                        java.util.Arrays.asList(PAD_ALPHAS).indexOf(String.valueOf(padAlpha(prefs))), v -> prefs.edit().putInt(PAD_ALPHA, Integer.parseInt(v)).apply());
                toggle("Botão Xbox na tela", "Um botão acima do PRO2SIR que vai para o PC, para jogos que pedem o botão Xbox.",
                        prefs.getBoolean(PAD_GUIDE, false), on -> prefs.edit().putBoolean(PAD_GUIDE, on).apply());
                section("Controle");
                int dz = prefs.getInt(DEADZONE, 7);
                choice("Zona morta dos analógicos", "Quanto o analógico pode mexer sem o jogo ver. Aumente se o personagem anda sozinho.",
                        DEADZONE_LABEL, DEADZONES, java.util.Arrays.asList(DEADZONES).indexOf(String.valueOf(dz)),
                        v -> prefs.edit().putInt(DEADZONE, Integer.parseInt(v)).apply());
                toggle("Inverter A/B e X/Y", "Para controles com os botões no lugar do Nintendo.", prefs.getBoolean(FLIP, false),
                        on -> prefs.edit().putBoolean(FLIP, on).apply());
                toggle("Vibrar o celular", "Quando o controle não vibra, o celular vibra no lugar dele.", prefs.getBoolean(VIBRATE, false),
                        on -> prefs.edit().putBoolean(VIBRATE, on).apply());
                toggle("Vários controles", "Cada controle ligado no celular vira um jogador no PC. Desligado: o PC sempre vê um controle, mesmo sem nenhum.",
                        prefs.getBoolean(MULTI, true), on -> prefs.edit().putBoolean(MULTI, on).apply());
                button(TESTER, this::test);
                section("Botões");
                info("Trocar de jogo", "Setas, L1 e R1");
                info("Jogar", "A");
                info("Opções do jogo (perfil, fundo, logo, ocultar)", "Y");
                info("Configurações", "Start (☰) ou engrenagem");
                info("Área de trabalho do PC", "X");
                info("Fechar o jogo aberto", "Select (View)");
                info("Menu durante o jogo", "Botão PRO2SIR da tela, Voltar, Guide ou segure Select");
                info("Botão Xbox no PC", "Segure o Guide");
                info("Teclado durante o jogo", "Toque com 3 dedos");
                break;
            }
            case PLAY:
                toggle("Mostrar a barra de desempenho", "Uma faixa discreta no canto da tela durante o jogo.",
                        prefs.getBoolean(GbHud.ON, true), on -> prefs.edit().putBoolean(GbHud.ON, on).apply());
                section("O que a barra mostra");
                for (int i = 0; i < GbHud.KEYS.length; i++) {
                    final String key = GbHud.KEYS[i];
                    toggle(GbHud.LABELS[i], null, GbHud.shown(prefs, key), on -> prefs.edit().putBoolean(key, on).apply());
                }
                note("A temperatura da CPU precisa do LibreHardwareMonitor no PC.");
                button("Histórico de jogo", () -> GbHistory.show(this));
                break;
            case PC:
                if (pc == null) note("O PC não respondeu. Ele precisa estar ligado, com o PRO2SIR aberto e atualizado, para mudar o monitor e as luzes.");
                else {
                    toggle("Manter monitor ligado", "Desligado: durante o jogo o PC deixa só a tela do celular ligada, para todo jogo abrir aqui.",
                            pc.optBoolean("keep"), on -> tellPc("keep"));
                    toggle("Luzes do PC", "Ligado: as luzes do PC apagam durante o jogo.", pc.optBoolean("night"), on -> tellPc("night"));
                    if (pc.optBoolean("canShutdown")) button("Desligar o PC", () -> GbSheet.confirm(this, "Desligar o PC?",
                            "O Windows desliga em 20 segundos. O que não foi salvo nos jogos abertos se perde.", "Desligar", () -> {
                                android.content.Context app = getApplicationContext();
                                new Thread(() -> {
                                    boolean ok = GbHud.set(pcUrl, pcToken, "shutdown", true);
                                    runOnUiThread(() -> Toast.makeText(app, ok ? "O PC desliga em 20 segundos." : "O PC não aceitou desligar. Desligue por lá.",
                                            Toast.LENGTH_LONG).show());
                                }).start();
                            }));
                }
                section("Fora de casa");
                note("Fora de casa o app procura o PC pela internet sozinho, usando o endereço que aprende quando você abre o PRO2SIR em casa. Se ainda não deu tempo de aprender, digite aqui o endereço que aparece no PRO2SIR do PC, em Aparelhos e convidados → Jogar fora de casa.");
                field("Endereço da sua casa", "ex.: 189.45.10.22", prefs.getString(REMOTE_ADDR, ""),
                        v -> prefs.edit().putString(REMOTE_ADDR, v).apply());
                note("Depois de salvar, volte para a tela inicial: o app tenta esse endereço quando não acha o PC na rede.");
                section("Outro PC");
                button("Trocar de PC ou parear outro", () -> {
                    startActivity(new Intent(this, PcView.class).putExtra(PcView.GB_PICK_PC, true));
                    finish();
                });
                break;
            case ABOUT: {
                View version = info("Versão do app", "build " + GbUpdater.currentBuild());
                version.setFocusable(true);
                version.setBackground(rowBg());
                final int[] taps = {0};
                Runnable unlock = () -> { if (!diagnostics) { diagnostics = true; show(ABOUT); } };
                version.setOnLongClickListener(v -> { unlock.run(); return true; });
                version.setOnClickListener(v -> { if (++taps[0] >= 5) unlock.run(); }); // without a long press: 5 taps
                if (pc != null) { // "v" in /metrics: a PC from before it says nothing
                    String v = pc.optString("v");
                    info("Versão do PC", v.isEmpty() ? "Antiga: atualize o PRO2SIR no PC" : v);
                }
                button("Procurar atualização", () -> GbUpdater.checkNow(this));
                toggle("Mostrar jogos ocultos", "Os jogos que você ocultou neste celular voltam para a lista.", prefs.getBoolean(SHOW_HIDDEN, false),
                        on -> prefs.edit().putBoolean(SHOW_HIDDEN, on).apply());
                if (diagnostics) {
                    button("Diagnóstico", () -> startActivity(new Intent(this, StreamSettings.class)));
                    note("As opções do motor de transmissão (codec, HDR e outras). Só mexa se souber o que está fazendo.");
                }
                break;
            }
        }
        page.scrollTo(0, 0);
        content.requestFocus();
    }

    // Changing resolution or FPS also resets the bitrate to the recommended value for the new combo.
    static void applyVideo(SharedPreferences prefs, String res, String fps) {
        if (res == null) res = prefs.getString(RES, "1920x1080");
        if (fps == null) fps = prefs.getString(FPS, "120");
        prefs.edit().putString(RES, res).putString(FPS, fps)
                .putInt(BITRATE, PreferenceConfiguration.getDefaultBitrate(res, fps)).apply();
    }

    private interface OnPick { void pick(String value); }
    private interface OnToggle { void set(boolean on); }

    private void section(String s) {
        TextView h = text(s.toUpperCase(), 11, true, GbSheet.DIM);
        h.setLetterSpacing(0.12f);
        h.setPadding(0, px(18), 0, px(2));
        content.addView(h);
    }

    private void note(String s) {
        TextView n = text(s, 12, false, GbSheet.DIM);
        n.setPadding(0, px(16), 0, 0);
        content.addView(n);
    }

    private LinearLayout item(String title, String help) {
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setPadding(0, px(16), 0, 0);
        box.addView(text(title, 16, true, GbSheet.TEXT));
        if (help != null) {
            TextView h = text(help, 13, false, GbSheet.DIM);
            h.setPadding(0, px(3), 0, 0);
            box.addView(h);
        }
        content.addView(box);
        return box;
    }

    private void choice(String title, String help, String[] labels, String[] values, int selected, OnPick onPick) {
        LinearLayout box = item(title, help);
        LinearLayout row = new LinearLayout(this);
        row.setPadding(0, px(10), 0, 0);
        TextView[] chips = new TextView[labels.length];
        for (int i = 0; i < labels.length; i++) {
            final int idx = i;
            TextView c = text(labels[i], 14, true, GbSheet.TEXT);
            c.setGravity(Gravity.CENTER);
            c.setPadding(px(16), px(10), px(16), px(10));
            c.setFocusable(true);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1);
            lp.rightMargin = px(10);
            row.addView(c, lp);
            chips[i] = c;
            c.setOnClickListener(v -> {
                for (int j = 0; j < chips.length; j++) styleChip(chips[j], j == idx);
                onPick.pick(values[idx]);
            });
            c.setOnFocusChangeListener((v, f) -> styleChip(c, Boolean.TRUE.equals(c.getTag())));
            styleChip(c, i == selected);
        }
        box.addView(row);
    }

    private void toggle(String title, String help, boolean on, OnToggle t) {
        LinearLayout r = new LinearLayout(this);
        r.setGravity(Gravity.CENTER_VERTICAL);
        r.setPadding(px(12), px(10), px(12), px(10));
        r.setFocusable(true);
        r.setBackground(rowBg());
        LinearLayout texts = new LinearLayout(this);
        texts.setOrientation(LinearLayout.VERTICAL);
        texts.addView(text(title, 15, true, GbSheet.TEXT));
        if (help != null) {
            TextView h = text(help, 12, false, GbSheet.DIM);
            h.setPadding(0, px(2), px(12), 0);
            texts.addView(h);
        }
        r.addView(texts, new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        TextView pill = text("", 11, true, GbSheet.TEXT);
        pill.setGravity(Gravity.CENTER);
        pill.setMinWidth(px(84));
        pill.setPadding(px(10), px(5), px(10), px(5));
        final boolean[] state = {on};
        stylePill(pill, on);
        r.addView(pill);
        r.setOnClickListener(v -> {
            state[0] = !state[0];
            stylePill(pill, state[0]);
            t.set(state[0]);
        });
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = px(8);
        content.addView(r, lp);
    }

    private View info(String title, String value) {
        LinearLayout r = new LinearLayout(this);
        r.setGravity(Gravity.CENTER_VERTICAL);
        r.setPadding(px(12), px(12), px(12), px(12));
        r.addView(text(title, 15, false, GbSheet.TEXT), new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        r.addView(text(value, 14, true, GbSheet.ORANGE));
        content.addView(r);
        return r;
    }

    // A text field: A opens the keyboard; saved when you press Concluído or leave the field.
    private void field(String title, String hint, String value, java.util.function.Consumer<String> save) {
        TextView t = text(title, 15, true, GbSheet.TEXT);
        t.setPadding(px(12), px(12), px(12), px(4));
        content.addView(t);
        android.widget.EditText e = new android.widget.EditText(this);
        e.setSingleLine(true);
        e.setText(value);
        e.setHint(hint);
        e.setHintTextColor(GbSheet.DIM);
        e.setTextColor(GbSheet.TEXT);
        e.setTextSize(TypedValue.COMPLEX_UNIT_SP, 16);
        e.setInputType(android.text.InputType.TYPE_CLASS_TEXT | android.text.InputType.TYPE_TEXT_VARIATION_URI);
        e.setImeOptions(android.view.inputmethod.EditorInfo.IME_ACTION_DONE);
        e.setPadding(px(14), px(12), px(14), px(12));
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(GbSheet.SHEET_2);
        bg.setCornerRadius(getResources().getDimension(R.dimen.gb_r_field));
        e.setBackground(bg);
        Runnable store = () -> {
            save.accept(e.getText().toString().trim());
            Toast.makeText(this, "Endereço salvo", Toast.LENGTH_SHORT).show();
        };
        e.setOnEditorActionListener((v, action, ev) -> { store.run(); v.clearFocus(); return false; });
        e.setOnFocusChangeListener((v, f) -> { if (!f && !e.getText().toString().trim().equals(value)) store.run(); });
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.leftMargin = lp.rightMargin = px(12);
        content.addView(e, lp);
    }

    private void button(String label, Runnable run) {
        TextView bt = text(label + "  ›", 15, true, GbSheet.TEXT);
        bt.setPadding(px(12), px(14), px(12), px(14));
        bt.setFocusable(true);
        bt.setBackground(rowBg());
        bt.setOnClickListener(v -> run.run());
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        lp.topMargin = px(8);
        content.addView(bt, lp);
    }

    // Controller focus: a light glass fill, never an orange border.
    private StateListDrawable rowBg() {
        StateListDrawable sl = new StateListDrawable();
        GradientDrawable on = new GradientDrawable();
        on.setColor(0x33FFFFFF);
        on.setCornerRadius(px(12));
        sl.addState(new int[]{android.R.attr.state_focused}, on);
        sl.addState(new int[]{android.R.attr.state_pressed}, on);
        sl.addState(new int[]{}, new ColorDrawable(0));
        return sl;
    }

    private GradientDrawable glass(int radius) {
        GradientDrawable g = new GradientDrawable(); // a solid sheet: glass is only for what floats
        g.setColor(GbSheet.SHEET);
        g.setCornerRadius(radius);
        g.setStroke(Math.max(1, px(1)), GbSheet.LINE);
        return g;
    }

    private void styleChip(TextView c, boolean selected) {
        c.setTag(selected);
        GradientDrawable bg = new GradientDrawable();
        bg.setCornerRadius(px(100));
        bg.setColor(selected ? GbSheet.ORANGE : 0x33FFFFFF);
        if (c.isFocused()) bg.setStroke(px(2), GbSheet.TEXT);
        c.setBackground(bg);
        c.setTextColor(selected ? GbSheet.ON_ORANGE : GbSheet.TEXT);
    }

    private void stylePill(TextView p, boolean on) {
        GradientDrawable g = new GradientDrawable();
        g.setCornerRadius(px(100));
        g.setColor(on ? GbSheet.ORANGE : 0x33FFFFFF);
        p.setBackground(g);
        p.setText(on ? "LIGADO" : "DESLIGADO");
        p.setTextColor(on ? GbSheet.ON_ORANGE : GbSheet.DIM);
    }

    private TextView text(String s, int sp, boolean bold, int color) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        t.setTextColor(color);
        if (bold) t.setTypeface(Typeface.DEFAULT_BOLD);
        return t;
    }

    private int px(int v) {
        return Math.round(v * dp);
    }
}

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
 * PRO2SIR settings: one tile per subject, with what it is set to now, all on one screen. What has only two states
 * changes right there; the others open a page. Works with the controller: the D-pad moves, A picks, B goes back.
 * Two of the tiles belong to the PC and change there at once.
 */
public class GbSettingsActivity extends Activity {
    // Moonlight preference keys (see PreferenceConfiguration)
    private static final String RES = "list_resolution", FPS = "list_fps", BITRATE = "seekbar_bitrate_kbps",
            PACING = "frame_pacing";
    static final String SHOW_HIDDEN = "gb_show_hidden";

    private static final int IMAGE = 0, SPEED = 1, BAR = 2, PAD = 3, MONITOR = 4, LIGHTS = 5, HIDDEN = 6, AWAY = 7, ABOUT = 8;
    private static final String[] NAMES = {"Imagem", "Desempenho", "Barra no jogo", "Controles",
            "Manter monitor ligado", "Luzes do PC", "Jogos ocultos", "Fora de casa", "Sobre"};
    private static final int[] ICONS = {R.drawable.gb_i_image, R.drawable.gb_i_speed, R.drawable.gb_i_bar, R.drawable.gb_i_pad,
            R.drawable.gb_i_monitor, R.drawable.gb_i_light, R.drawable.gb_i_eye, R.drawable.gb_i_away, R.drawable.gb_i_about};
    private static final String AWAY_PAGE = "gb_away"; // extra: open straight on "Fora de casa"
    static final String REMOTE_ADDR = "gb_remote_addr"; // typed address of the home PC for playing away from home
    private static final String PC_UUID = "gb_pc_uuid", PC_HOST = "gb_pc_host"; // extras: the PC whose tiles these are

    private SharedPreferences prefs;
    private LinearLayout grid, content;
    private ScrollView page;
    private TextView where;
    private final View[] tiles = new View[NAMES.length];
    private int current = -1; // the page that is open; -1 = the tiles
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
        all.setPadding(px(36), px(22), px(36), px(18));
        all.setOrientation(LinearLayout.VERTICAL);
        root.addView(all);

        LinearLayout top = new LinearLayout(this);
        top.setGravity(Gravity.CENTER_VERTICAL);
        SpannableString brand = new SpannableString("PRO2SIR");
        brand.setSpan(new ForegroundColorSpan(GbSheet.ORANGE), 3, 4, 0);
        TextView b = text("", 18, false, GbSheet.TEXT);
        b.setText(brand);
        b.setTypeface(androidx.core.content.res.ResourcesCompat.getFont(this, R.font.audiowide));
        top.addView(b);
        where = text("", 18, true, GbSheet.DIM);
        top.addView(where);
        top.addView(new View(this), new LinearLayout.LayoutParams(0, 1, 1));
        top.addView(text("A  Escolher      B  Voltar", 12, true, GbSheet.DIM));
        all.addView(top);

        FrameLayout body = new FrameLayout(this);
        LinearLayout.LayoutParams blp = new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1);
        blp.topMargin = px(14);
        all.addView(body, blp);

        grid = new LinearLayout(this);
        grid.setOrientation(LinearLayout.VERTICAL);
        body.addView(grid);
        LinearLayout line = null;
        for (int i = 0; i < NAMES.length; i++) {
            if (i % 5 == 0) {
                line = new LinearLayout(this);
                grid.addView(line, new LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1));
            }
            tiles[i] = tile(i);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.MATCH_PARENT, 1);
            lp.setMargins(px(5), px(5), px(5), px(5));
            line.addView(tiles[i], lp);
        }
        for (int i = NAMES.length; i % 5 != 0; i++) line.addView(new View(this), new LinearLayout.LayoutParams(0, 1, 1)); // last row keeps the tile size

        page = new ScrollView(this);
        page.setVerticalScrollBarEnabled(false);
        page.setBackground(glass(px(20)));
        content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(px(24), px(6), px(24), px(24));
        page.addView(content);
        body.addView(page);

        setContentView(root);
        show(getIntent().getBooleanExtra(AWAY_PAGE, false) ? AWAY : -1);
    }

    static Intent away(Activity from, com.limelight.nvstream.http.ComputerDetails pc) {
        return open(from, pc).putExtra(AWAY_PAGE, true);
    }

    /** The settings, with the two PC tiles talking to this PC (null: they say it wasn't found). */
    static Intent open(Activity from, com.limelight.nvstream.http.ComputerDetails pc) {
        Intent i = new Intent(from, GbSettingsActivity.class);
        if (pc != null && pc.uuid != null && pc.activeAddress != null)
            i.putExtra(PC_UUID, pc.uuid).putExtra(PC_HOST, pc.activeAddress.address);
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
                    runOnUiThread(() -> { asking = false; pc = m; values(); });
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

    private View tile(int i) {
        LinearLayout t = new LinearLayout(this);
        t.setOrientation(LinearLayout.VERTICAL);
        t.setGravity(Gravity.CENTER_VERTICAL);
        t.setPadding(px(16), px(8), px(10), px(8));
        t.setFocusable(true);
        StateListDrawable bg = new StateListDrawable();
        GradientDrawable on = glass(px(18));
        on.setColor(0x40FFFFFF);
        bg.addState(new int[]{android.R.attr.state_focused}, on);
        bg.addState(new int[]{android.R.attr.state_pressed}, on);
        bg.addState(new int[]{}, glass(px(18)));
        t.setBackground(bg);
        android.widget.ImageView icon = new android.widget.ImageView(this);
        icon.setImageResource(ICONS[i]);
        icon.setColorFilter(GbSheet.ORANGE);
        t.addView(icon, new LinearLayout.LayoutParams(px(30), px(30)));
        TextView name = text(NAMES[i], 15, true, GbSheet.TEXT);
        name.setMaxLines(2);
        name.setPadding(0, px(10), 0, 0);
        t.addView(name);
        TextView value = text("", 12, false, GbSheet.DIM);
        value.setMaxLines(2);
        value.setPadding(0, px(2), 0, 0);
        t.addView(value);
        t.setTag(value);
        t.setOnClickListener(v -> pick(i));
        return t;
    }

    // Two-state tiles change right here; the others open their page.
    private void pick(int i) {
        switch (i) {
            case HIDDEN: prefs.edit().putBoolean(SHOW_HIDDEN, !prefs.getBoolean(SHOW_HIDDEN, false)).apply(); break;
            case MONITOR: tellPc("keep"); return;
            case LIGHTS: tellPc("night"); return;
            default: show(i); return;
        }
        values();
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
        values();
        asking = true;
        new Thread(() -> {
            boolean ok = GbHud.set(pcUrl, pcToken, what, on);
            org.json.JSONObject m = askPcNow();
            runOnUiThread(() -> {
                asking = false;
                pc = m;
                values();
                if (!ok && !isFinishing()) Toast.makeText(this, "O PC não aceitou a mudança. Tente de novo.", Toast.LENGTH_LONG).show();
            });
        }).start();
    }

    private void values() {
        String fps = prefs.getString(FPS, "120"), pacing = prefs.getString(PACING, "latency"), away = prefs.getString(REMOTE_ADDR, "");
        String[] v = {
                (prefs.getString(RES, "1920x1080").startsWith("1280") ? "720p" : "1080p") + " · " + fps + " FPS",
                pacing.equals("balanced") ? "Equilibrado" : pacing.equals("smoothness") ? "Mais suave" : "Menor atraso",
                prefs.getBoolean(GbHud.ON, true) ? "Ligada" : "Desligada",
                prefs.getString(Game.GB_TOUCH, "direct").equals("trackpad") ? "Toque: touchpad" : "Toque: direto",
                pc == null ? "PC não encontrado" : pc.optBoolean("keep") ? "Ligado" : "Desliga no jogo",
                pc == null ? "PC não encontrado" : pc.optBoolean("night") ? "Apagam no jogo" : "Ficam acesas",
                prefs.getBoolean(SHOW_HIDDEN, false) ? "Aparecendo" : "Escondidos",
                away.isEmpty() ? "Automático" : away,
                "Versão " + GbUpdater.currentBuild()};
        boolean[] on = {false, false, false, false, pc != null && pc.optBoolean("keep"), pc != null && pc.optBoolean("night"), prefs.getBoolean(SHOW_HIDDEN, false), false, false};
        for (int i = 0; i < v.length; i++) {
            TextView t = (TextView) tiles[i].getTag();
            t.setText(v[i]);
            t.setTextColor(on[i] ? GbSheet.ORANGE : GbSheet.DIM);
            tiles[i].setContentDescription(NAMES[i] + ": " + v[i]);
            tiles[i].setAlpha((i == MONITOR || i == LIGHTS) && pc == null ? 0.55f : 1f);
        }
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (current >= 0) show(current); // values may have changed in the advanced options
        else values();
        askPc.run();
    }

    @Override
    public void onWindowFocusChanged(boolean hasFocus) {
        super.onWindowFocusChanged(hasFocus);
        if (hasFocus) UiHelper.gbImmersive(this);
    }

    private void show(int idx) {
        int from = current;
        current = idx;
        where.setText("   " + (idx < 0 ? "Configurações" : NAMES[idx]));
        grid.setVisibility(idx < 0 ? View.VISIBLE : View.GONE);
        page.setVisibility(idx < 0 ? View.GONE : View.VISIBLE);
        if (idx < 0) {
            values();
            tiles[Math.max(0, from)].requestFocus();
            return;
        }
        content.removeAllViews();
        switch (idx) {
            case IMAGE: {
                String res = prefs.getString(RES, "1920x1080");
                choice("Resolução", "Quantos pontos a imagem tem. 1080p é mais nítida e usa mais Wi-Fi; 720p ajuda se travar.",
                        new String[]{"720p", "1080p"}, new String[]{"1280x720", "1920x1080"}, res.startsWith("1280") ? 0 : 1, v -> applyVideo(prefs, v, null));
                String fps = prefs.getString(FPS, "120");
                choice("Taxa de quadros", "Quantas imagens por segundo. 120 FPS aproveita a tela do seu celular; pede Wi-Fi 5 GHz e um PC que rode o jogo a 120.",
                        new String[]{"60 FPS", "90 FPS", "120 FPS"}, new String[]{"60", "90", "120"}, fps.equals("60") ? 0 : fps.equals("90") ? 1 : 2, v -> applyVideo(prefs, null, v));
                String q = prefs.getString(Game.GB_QUALITY, "auto");
                choice("Qualidade da transmissão", "Quanto de dados a imagem usa. Automática: a melhor no Wi-Fi e leve no 4G/5G. Leve: menos travadas e menos atraso em conexão fraca, imagem um pouco menos nítida.",
                        new String[]{"Automática", "Alta", "Média", "Leve"}, Game.GB_Q, Math.max(0, java.util.Arrays.asList(Game.GB_Q).indexOf(q)),
                        v -> prefs.edit().putString(Game.GB_QUALITY, v).apply());
                note("Vale a partir do próximo jogo que você abrir. Durante o jogo, o menu do jogo (Voltar, Guide ou segure Select) muda isso na hora.");
                break;
            }
            case SPEED: {
                String pacing = prefs.getString(PACING, "latency");
                choice("Modo de desempenho", "Menor atraso: o controle responde mais rápido, pode ter pequenas travadas. Mais suave: imagem sem engasgos, com um pouco mais de atraso.",
                        new String[]{"Menor atraso", "Equilibrado", "Mais suave"}, new String[]{"latency", "balanced", "smoothness"},
                        pacing.equals("balanced") ? 1 : pacing.equals("smoothness") ? 2 : 0, v -> prefs.edit().putString(PACING, v).apply());
                break;
            }
            case BAR:
                toggle("Mostrar a barra de desempenho", "Uma faixa discreta no canto da tela durante o jogo.",
                        prefs.getBoolean(GbHud.ON, true), on -> prefs.edit().putBoolean(GbHud.ON, on).apply());
                section("O que aparece");
                for (int i = 0; i < GbHud.KEYS.length; i++) {
                    final String key = GbHud.KEYS[i];
                    toggle(GbHud.LABELS[i], null, GbHud.shown(prefs, key), on -> prefs.edit().putBoolean(key, on).apply());
                }
                note("Durante o jogo isso também muda no menu do jogo (Voltar, Guide ou segure Select). A temperatura da CPU precisa do LibreHardwareMonitor no PC.");
                button("Histórico de jogo", () -> GbHistory.show(this));
                break;
            case PAD:
                String touch = prefs.getString(Game.GB_TOUCH, "direct");
                choice("Toque na tela", "Direto: o PC clica onde você toca (toque longo = botão direito). Touchpad: o dedo move a setinha, como no notebook.",
                        new String[]{"Direto", "Touchpad"}, new String[]{"direct", "trackpad"}, touch.equals("trackpad") ? 1 : 0,
                        v -> prefs.edit().putString(Game.GB_TOUCH, v).apply());
                section("Botões");
                info("Trocar de jogo", "Setas, L1 e R1");
                info("Jogar", "A");
                info("Opções do jogo (fundo, logo, ocultar)", "Y");
                info("Área de trabalho do PC", "X");
                info("Menu durante o jogo", "Voltar, Guide ou segure Select");
                info("Fundo e logo de cada jogo", "Y no jogo → Personalizar");
                info("Ver outra tela do PC", "Menu do jogo → Trocar de tela");
                button("Testar controles conectados", () -> startActivity(new Intent(this, GbPadsActivity.class)));
                break;
            case AWAY:
                note("Fora de casa o app procura o PC pela internet sozinho, usando o endereço que aprende quando você abre o PRO2SIR em casa. Se ainda não deu tempo de aprender, digite aqui o endereço que aparece no PRO2SIR do PC, na página Celular → Jogar fora de casa.");
                field("Endereço da sua casa", "ex.: 189.45.10.22", prefs.getString(REMOTE_ADDR, ""),
                        v -> prefs.edit().putString(REMOTE_ADDR, v).apply());
                note("Depois de salvar, volte para a tela inicial: o app tenta esse endereço quando não acha o PC na rede.");
                break;
            case ABOUT:
                info("Versão do app", "build " + GbUpdater.currentBuild());
                button("Procurar atualização", () -> GbUpdater.checkNow(this));
                button("Trocar de PC ou parear outro", () -> {
                    startActivity(new Intent(this, PcView.class).putExtra(PcView.GB_PICK_PC, true));
                    finish();
                });
                button("Opções avançadas", () -> startActivity(new Intent(this, StreamSettings.class)));
                note("As opções avançadas são as do motor de transmissão; só mexa se souber o que está fazendo.");
                break;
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

    private void info(String title, String value) {
        LinearLayout r = new LinearLayout(this);
        r.setGravity(Gravity.CENTER_VERTICAL);
        r.setPadding(px(12), px(12), px(12), px(12));
        r.addView(text(title, 15, false, GbSheet.TEXT), new LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1));
        r.addView(text(value, 14, true, GbSheet.ORANGE));
        content.addView(r);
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

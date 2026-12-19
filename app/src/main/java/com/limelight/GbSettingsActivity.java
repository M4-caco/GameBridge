package com.limelight;

import android.app.Activity;
import android.content.Intent;
import android.content.SharedPreferences;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.preference.PreferenceManager;
import android.text.SpannableString;
import android.text.style.ForegroundColorSpan;
import android.util.TypedValue;
import android.view.Gravity;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.Switch;
import android.widget.TextView;

import com.limelight.preferences.PreferenceConfiguration;
import com.limelight.preferences.StreamSettings;

/** PRO2SIR simple settings: the few options that matter, each with a plain explanation. Advanced ones stay in StreamSettings. */
public class GbSettingsActivity extends Activity {
    // Moonlight preference keys (see PreferenceConfiguration)
    private static final String RES = "list_resolution", FPS = "list_fps", BITRATE = "seekbar_bitrate_kbps",
            PACING = "frame_pacing", HOST_AUDIO = "checkbox_host_audio", PERF = "checkbox_enable_perf_overlay";
    static final String SHOW_HIDDEN = "gb_show_hidden";

    private SharedPreferences prefs;
    private LinearLayout list;
    private float dp;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        prefs = PreferenceManager.getDefaultSharedPreferences(this);
        dp = getResources().getDisplayMetrics().density;
        com.limelight.utils.UiHelper.gbImmersive(this);
        build();
    }

    @Override
    protected void onResume() {
        super.onResume();
        build(); // values may have changed in the advanced screen
    }

    private void build() {
        list = new LinearLayout(this);
        list.setOrientation(LinearLayout.VERTICAL);
        int pad = px(28);
        list.setPadding(pad, px(20), pad, px(28));

        LinearLayout top = new LinearLayout(this);
        top.setGravity(Gravity.CENTER_VERTICAL);
        TextView back = text("‹", 30, true, 0xFFF2F2F2);
        back.setPadding(0, 0, px(16), 0);
        back.setOnClickListener(v -> finish());
        top.addView(back);
        SpannableString brand = new SpannableString("PRO2SIR");
        brand.setSpan(new ForegroundColorSpan(0xFFFF6A00), 3, 4, 0);
        TextView b = text("", 18, false, 0xFFF2F2F2);
        b.setText(brand);
        b.setTypeface(androidx.core.content.res.ResourcesCompat.getFont(this, R.font.audiowide));
        top.addView(b);
        TextView t = text("   Configurações", 18, true, 0xFF9E9E9E);
        top.addView(t);
        list.addView(top);

        String res = prefs.getString(RES, "1920x1080");
        choice("Qualidade da imagem",
                "Alta deixa a imagem mais nítida e usa mais Wi-Fi. Se travar ou pixelar, use Econômica.",
                new String[]{"Econômica · 720p", "Alta · 1080p"},
                new String[]{"1280x720", "1920x1080"}, res.startsWith("1280") ? 0 : 1, v -> setVideo(v, null));

        String fps = prefs.getString(FPS, "120");
        choice("Fluidez",
                "Quadros por segundo enviados ao celular. 120 aproveita a tela do seu celular, mas pede Wi-Fi 5 GHz e um PC que rode o jogo a 120.",
                new String[]{"60 FPS", "90 FPS", "120 FPS"},
                new String[]{"60", "90", "120"}, fps.equals("60") ? 0 : fps.equals("90") ? 1 : 2, v -> setVideo(null, v));

        String pacing = prefs.getString(PACING, "latency");
        choice("Modo de desempenho",
                "Menor atraso: o controle responde mais rápido, pode ter pequenas travadas. Mais suave: imagem sem engasgos, com um pouco mais de atraso.",
                new String[]{"Menor atraso", "Equilibrado", "Mais suave"},
                new String[]{"latency", "balanced", "smoothness"},
                pacing.equals("balanced") ? 1 : pacing.equals("smoothness") ? 2 : 0,
                v -> prefs.edit().putString(PACING, v).apply());

        toggle("Som só no celular", "O som do jogo sai no celular e o PC fica em silêncio.",
                !prefs.getBoolean(HOST_AUDIO, false), on -> prefs.edit().putBoolean(HOST_AUDIO, !on).apply());
        toggle("Mostrar FPS e atraso na tela", "Mostra no canto da tela os quadros por segundo e o atraso da rede durante o jogo.",
                prefs.getBoolean(PERF, false), on -> prefs.edit().putBoolean(PERF, on).apply());
        toggle("Barra de desempenho no jogo", "Uma faixa discreta no canto com FPS, 1% low, GPU, CPU e memória do PC. Durante o jogo, segure Select (o botão de dois quadrados) para escolher o que aparece.",
                prefs.getBoolean(GbHud.ON, true), on -> prefs.edit().putBoolean(GbHud.ON, on).apply());
        for (int i = 0; i < GbHud.KEYS.length; i++) {
            final String key = GbHud.KEYS[i];
            toggle("   " + GbHud.LABELS[i], "Mostrar na barra", prefs.getBoolean(key, true), on -> prefs.edit().putBoolean(key, on).apply());
        }
                toggle("Mostrar jogos ocultos", "Mostra na lista os jogos que você escondeu (aparecem mais apagados).",
                prefs.getBoolean(SHOW_HIDDEN, false), on -> prefs.edit().putBoolean(SHOW_HIDDEN, on).apply());

        LinearLayout ver = card("Versão do app", "PRO2SIR build " + GbUpdater.currentBuild() + ". O app avisa sozinho quando sai versão nova.");
        TextView upd = text("Procurar atualização", 14, true, 0xFF111111);
        upd.setPadding(px(18), px(10), px(18), px(10));
        upd.setFocusable(true);
        GradientDrawable ubg = new GradientDrawable();
        ubg.setCornerRadius(px(100));
        ubg.setColor(0xFFFF6A00);
        upd.setBackground(ubg);
        upd.setOnFocusChangeListener((v, f) -> ubg.setStroke(f ? px(3) : 0, 0xFFFFFFFF));
        upd.setOnClickListener(v -> GbUpdater.checkNow(this));
        LinearLayout.LayoutParams ulp = new LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        ulp.topMargin = px(12);
        ver.addView(upd, ulp);

        TextView adv = text("Configurações avançadas  ›", 15, true, 0xFFFF6A00);
        adv.setPadding(0, px(26), 0, px(8));
        adv.setOnClickListener(v -> startActivity(new Intent(this, StreamSettings.class)));
        adv.setFocusable(true);
        adv.setOnFocusChangeListener((v, f) -> adv.setTextColor(f ? 0xFFFFFFFF : 0xFFFF6A00));
        list.addView(adv);

        ScrollView sv = new ScrollView(this);
        sv.setBackgroundColor(0xFF1A1A1A);
        sv.addView(list);
        setContentView(sv);
    }

    // Changing resolution or FPS also resets the bitrate to Moonlight's recommended value for the new combo.
    private void setVideo(String res, String fps) {
        applyVideo(prefs, res, fps);
    }

    static void applyVideo(SharedPreferences prefs, String res, String fps) {
        if (res == null) res = prefs.getString(RES, "1920x1080");
        if (fps == null) fps = prefs.getString(FPS, "120");
        prefs.edit().putString(RES, res).putString(FPS, fps)
                .putInt(BITRATE, PreferenceConfiguration.getDefaultBitrate(res, fps)).apply();
    }

    private interface OnPick { void pick(String value); }
    private interface OnToggle { void set(boolean on); }

    private void choice(String title, String help, String[] labels, String[] values, int selected, OnPick onPick) {
        LinearLayout card = card(title, help);
        LinearLayout row = new LinearLayout(this);
        row.setPadding(0, px(12), 0, 0);
        TextView[] chips = new TextView[labels.length];
        for (int i = 0; i < labels.length; i++) {
            final int idx = i;
            TextView c = text(labels[i], 14, true, 0xFFF2F2F2);
            c.setGravity(Gravity.CENTER);
            c.setPadding(px(18), px(10), px(18), px(10));
            c.setFocusable(true);
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1);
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
        card.addView(row);
    }

    private void toggle(String title, String help, boolean on, OnToggle onToggle) {
        LinearLayout card = card(null, null);
        card.setOrientation(LinearLayout.HORIZONTAL);
        card.setGravity(Gravity.CENTER_VERTICAL);
        LinearLayout texts = new LinearLayout(this);
        texts.setOrientation(LinearLayout.VERTICAL);
        texts.addView(text(title, 16, true, 0xFFF2F2F2));
        TextView h = text(help, 13, false, 0xFF9E9E9E);
        h.setPadding(0, px(4), px(16), 0);
        texts.addView(h);
        card.addView(texts, new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1));
        Switch sw = new Switch(this);
        sw.setChecked(on);
        sw.setOnCheckedChangeListener((v, checked) -> onToggle.set(checked));
        sw.setFocusable(false); // the whole card is the focus target, A toggles it
        card.addView(sw);
        card.setFocusable(true);
        card.setOnClickListener(v -> sw.toggle());
        GradientDrawable bg = (GradientDrawable) card.getBackground();
        card.setOnFocusChangeListener((v, f) -> bg.setStroke(f ? px(3) : 0, 0xFFFFFFFF));
    }

    private LinearLayout card(String title, String help) {
        LinearLayout card = new LinearLayout(this);
        card.setOrientation(LinearLayout.VERTICAL);
        card.setPadding(px(20), px(16), px(20), px(16));
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(0xFF262626);
        bg.setCornerRadius(px(14));
        card.setBackground(bg);
        if (title != null) card.addView(text(title, 16, true, 0xFFF2F2F2));
        if (help != null) {
            TextView h = text(help, 13, false, 0xFF9E9E9E);
            h.setPadding(0, px(4), 0, 0);
            card.addView(h);
        }
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT);
        lp.topMargin = px(14);
        list.addView(card, lp);
        return card;
    }

    // Controller focus shows as a white ring (no orange border, matching the games screen).
    private void styleChip(TextView c, boolean selected) {
        c.setTag(selected);
        GradientDrawable bg = new GradientDrawable();
        bg.setCornerRadius(px(100));
        bg.setColor(selected ? 0xFFFF6A00 : 0xFF333333);
        if (c.isFocused()) bg.setStroke(px(3), 0xFFFFFFFF);
        c.setBackground(bg);
        c.setTextColor(selected ? 0xFF111111 : 0xFFF2F2F2);
    }

    private TextView text(String s, int sp, boolean bold, int color) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        t.setTextColor(color);
        if (bold) t.setTypeface(Typeface.DEFAULT_BOLD);
        return t;
    }

    private int px(int v) { return Math.round(v * dp); }
}

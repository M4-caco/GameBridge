package com.limelight;

import static org.junit.Assert.assertEquals;

import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.HashMap;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

import org.junit.Test;

// The colors in GbSheet (for code without a Context) must be the ones in gb_colors.xml.
public class GbColorsTest {
    @Test
    public void javaTokensMatchTheResources() throws Exception {
        String xml = new String(Files.readAllBytes(Paths.get("src/main/res/values/gb_colors.xml")), StandardCharsets.UTF_8);
        Map<String, Integer> res = new HashMap<>();
        Matcher m = Pattern.compile("<color name=\"(gb_\\w+)\">#([0-9A-Fa-f]{6,8})</color>").matcher(xml);
        while (m.find()) {
            String hex = m.group(2).length() == 6 ? "FF" + m.group(2) : m.group(2);
            res.put(m.group(1), (int) Long.parseLong(hex, 16));
        }
        Object[][] pairs = {
                {"gb_chao", GbSheet.FLOOR}, {"gb_chao_2", GbSheet.FLOOR_2}, {"gb_folha", GbSheet.SHEET}, {"gb_folha_2", GbSheet.SHEET_2},
                {"gb_contorno", GbSheet.LINE}, {"gb_contorno_forte", GbSheet.LINE_STRONG},
                {"gb_vidro", GbSheet.GLASS}, {"gb_vidro_solido", GbSheet.GLASS_SOLID}, {"gb_vidro_borda", GbSheet.GLASS_EDGE},
                {"gb_texto", GbSheet.TEXT}, {"gb_texto_2", GbSheet.DIM}, {"gb_texto_3", GbSheet.FAINT},
                {"gb_marca", GbSheet.ORANGE}, {"gb_marca_forte", GbSheet.ORANGE_HI}, {"gb_marca_escura", GbSheet.ORANGE_DARK},
                {"gb_sobre_marca", GbSheet.ON_ORANGE}, {"gb_marca_suave", GbSheet.ORANGE_SOFT},
                {"gb_ok", GbSheet.OK}, {"gb_aviso", GbSheet.WARN}, {"gb_perigo", GbSheet.DANGER}};
        assertEquals("every token has a pair here", pairs.length, res.size());
        for (Object[] p : pairs) assertEquals((String) p[0], Integer.toHexString((Integer) p[1]), Integer.toHexString(res.get(p[0])));
    }
}

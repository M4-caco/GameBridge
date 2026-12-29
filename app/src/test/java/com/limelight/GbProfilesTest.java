package com.limelight;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;

import org.junit.Test;

public class GbProfilesTest {
    @Test
    public void parseToleratesMissingAndOldValues() {
        assertArrayEquals(new String[]{"", "", ""}, GbProfiles.parse(null));
        assertArrayEquals(new String[]{"1280x720", "", ""}, GbProfiles.parse("1280x720"));
        assertArrayEquals(new String[]{"", "60", "low"}, GbProfiles.parse(";60;low"));
    }

    @Test
    public void profileWinsOnlyWhereItHasAValue() {
        assertArrayEquals(new String[]{"1920x1080", "120"}, GbProfiles.video(GbProfiles.parse(""), "1920x1080", "120"));
        assertArrayEquals(new String[]{"1280x720", "120"}, GbProfiles.video(GbProfiles.parse("1280x720;;"), "1920x1080", "120"));
        assertArrayEquals(new String[]{"1920x1080", "60"}, GbProfiles.video(GbProfiles.parse(";60;"), "1920x1080", "120"));
    }

    @Test
    public void sessionAveragesSkipMissingReadings() {
        GbSessionStats s = new GbSessionStats();
        assertEquals(-1, s.avgFps(), 0);
        s.sample(60, 50, 10, 0, 20000);
        s.sample(-1, -1, -1, -1, -1);
        s.sample(120, 100, 20, 3, 10000);
        assertEquals(90, s.avgFps(), 0.01);
        assertEquals(75, s.avgLow(), 0.01);
        assertEquals(15, s.avgPing());
        assertEquals(15000, s.avgRxKbps());
        assertEquals(3, s.worstLoss, 0);
    }
}

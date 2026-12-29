package com.limelight;

import static org.junit.Assert.assertEquals;

import org.junit.Test;

public class GbAdaptTest {
    // Feeds n seconds of the same reading; returns the last change asked for (-1 = none).
    private static int feed(GbAdapt a, long[] t, int n, float loss, int ping) {
        int last = -1;
        for (int i = 0; i < n; i++) {
            int r = a.step(t[0], loss, ping, 60, 60, 20000);
            if (r != -1) last = r;
            t[0] += 1000;
        }
        return last;
    }

    @Test
    public void cleanNetworkNeverChanges() {
        GbAdapt a = new GbAdapt(20000, 20000);
        assertEquals(-1, feed(a, new long[]{0}, 600, 0, 8));
    }

    @Test
    public void oneBadSecondIsIgnored() {
        GbAdapt a = new GbAdapt(20000, 20000);
        long[] t = {0};
        feed(a, t, 30, 0, 8);
        assertEquals(-1, feed(a, t, 1, 20, 8));
        assertEquals(-1, feed(a, t, 30, 0, 8));
    }

    @Test
    public void lastingLossStepsDownThenWaits() {
        GbAdapt a = new GbAdapt(20000, 20000);
        long[] t = {0};
        feed(a, t, 20, 0, 8);
        assertEquals(14000, feed(a, t, 5, 5, 8));
        assertEquals(-1, feed(a, t, 10, 5, 8)); // calm for 15 s after a change
        assertEquals(9800, feed(a, t, 10, 5, 8));
    }

    @Test
    public void neverBelowTheFloor() {
        GbAdapt a = new GbAdapt(20000, 3500);
        long[] t = {0};
        feed(a, t, 20, 0, 8);
        assertEquals(GbAdapt.MIN_KBPS, feed(a, t, 20, 9, 8));
        assertEquals(-1, feed(a, t, 60, 9, 8));
    }

    @Test
    public void risingPingCountsAsTrouble() {
        GbAdapt a = new GbAdapt(20000, 20000);
        long[] t = {0};
        feed(a, t, 20, 0, 10);
        assertEquals(14000, feed(a, t, 5, 0, 90));
    }

    @Test
    public void noDataIsNeutral() {
        GbAdapt a = new GbAdapt(20000, 10000);
        assertEquals(-1, feed(a, new long[]{0}, 600, -1, -1));
    }

    @Test
    public void climbsBackSlowlyAndStopsAtTarget() {
        GbAdapt a = new GbAdapt(20000, 10000); // reopened after a drop
        long[] t = {0};
        assertEquals(-1, feed(a, t, 119, 0, 8));
        assertEquals(12500, feed(a, t, 2, 0, 8));
        feed(a, t, 120, 0, 8);
        feed(a, t, 120, 0, 8);
        feed(a, t, 120, 0, 8);
        assertEquals(20000, a.current());
        assertEquals(-1, feed(a, t, 300, 0, 8));
    }
}

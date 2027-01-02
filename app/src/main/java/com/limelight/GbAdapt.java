package com.limelight;

/**
 * Adaptive quality for the Android stream. The stream can't change its bitrate while running, so every change
 * means reopening it (a short black screen): it steps down only after trouble that lasts, and climbs back slowly.
 * Pure logic, called once a second with what the decoder measured; -1 means "no data" and counts as neither good nor bad.
 */
final class GbAdapt {
    static final int MIN_KBPS = 3000;
    static final int WINDOW_S = 10, BAD_TO_DROP = 4; // 4 bad seconds out of the last 10
    static final long DOWN_GAP_MS = 15_000, UP_AFTER_MS = 120_000; // calm after a change; clean time before climbing

    private final int target;
    private int current;
    private final boolean[] badLog = new boolean[WINDOW_S];
    private final int[] pings = new int[WINDOW_S]; // MAX_VALUE = no data
    private int logPos, badCount;
    private long lastChangeMs = -1, cleanSinceMs = -1;
    private int bestPing = Integer.MAX_VALUE;

    GbAdapt(int targetKbps, int startKbps) {
        target = targetKbps;
        current = Math.max(Math.min(startKbps, targetKbps), Math.min(MIN_KBPS, targetKbps));
        java.util.Arrays.fill(pings, Integer.MAX_VALUE);
    }

    int current() {
        return current;
    }

    /** Once a second. Returns the bitrate to switch to, or -1 to stay. */
    int step(long nowMs, float lossPct, int pingMs, float fps, int wantedFps, int rxKbps) {
        if (lastChangeMs < 0) lastChangeMs = cleanSinceMs = nowMs; // the stream just (re)opened
        if (pingMs > 0) bestPing = Math.min(bestPing, pingMs);
        pings[logPos] = pingMs > 0 ? pingMs : Integer.MAX_VALUE;
        int lowest = Integer.MAX_VALUE;
        for (int p : pings) lowest = Math.min(lowest, p);
        // Lost frames are the network. A ping that never comes down for the whole window means its buffers are full; one that
        // jumps and comes back is only the Wi-Fi (its power saving alone adds 100 ms now and then), and a lower quality won't fix it.
        // FPS is left out: a game in a menu or capped at 60 sends fewer frames with nothing wrong with the network.
        boolean lag = pingMs > 0 && lowest > bestPing * 2 + 100;
        boolean bad = lossPct >= 2 || lag;
        boolean clean = lossPct >= 0 && lossPct < 0.5f && pingMs > 0 && !lag;

        if (badLog[logPos]) badCount--;
        badLog[logPos] = bad;
        if (bad) badCount++;
        logPos = (logPos + 1) % WINDOW_S;
        if (!clean) cleanSinceMs = nowMs;

        if (badCount >= BAD_TO_DROP && nowMs - lastChangeMs >= DOWN_GAP_MS && current > MIN_KBPS) {
            return change(nowMs, Math.max(MIN_KBPS, current * 70 / 100));
        }
        if (current < target && nowMs - cleanSinceMs >= UP_AFTER_MS && nowMs - lastChangeMs >= UP_AFTER_MS) {
            return change(nowMs, Math.min(target, current * 125 / 100));
        }
        return -1;
    }

    private int change(long nowMs, int kbps) {
        current = kbps;
        lastChangeMs = cleanSinceMs = nowMs;
        java.util.Arrays.fill(badLog, false);
        java.util.Arrays.fill(pings, Integer.MAX_VALUE);
        badCount = 0;
        bestPing = Integer.MAX_VALUE; // what is normal now: a slow ping that stays wasn't the bitrate
        return kbps;
    }
}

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
    private int logPos, badCount;
    private long lastChangeMs = -1, cleanSinceMs = -1;
    private int bestPing = Integer.MAX_VALUE;

    GbAdapt(int targetKbps, int startKbps) {
        target = targetKbps;
        current = Math.max(Math.min(startKbps, targetKbps), Math.min(MIN_KBPS, targetKbps));
    }

    int current() {
        return current;
    }

    /** Once a second. Returns the bitrate to switch to, or -1 to stay. */
    int step(long nowMs, float lossPct, int pingMs, float fps, int wantedFps, int rxKbps) {
        if (lastChangeMs < 0) lastChangeMs = cleanSinceMs = nowMs; // the stream just (re)opened
        if (pingMs > 0) bestPing = Math.min(bestPing, pingMs);
        // Lost frames are the network; a slow ping well above this connection's best means its buffers are filling up.
        // FPS is left out: a game in a menu or capped at 60 sends fewer frames with nothing wrong with the network.
        boolean lag = pingMs > 0 && bestPing != Integer.MAX_VALUE && pingMs > bestPing * 2 + 40;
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
        badCount = 0;
        return kbps;
    }
}

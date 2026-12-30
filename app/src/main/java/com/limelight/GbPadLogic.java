package com.limelight;

import com.limelight.nvstream.input.ControllerPacket;

/**
 * Layout, hit testing and stick math of the on-screen controller (GbTouchPad), in the units of the design
 * (Controle v4, 960×440: 1 unit = 1 dp at size M on a 440 dp tall screen). Pure Java, tested on the JVM.
 */
final class GbPadLogic {
    static final int LT = 0, LB = 1, RT = 2, RB = 3, L3 = 4, R3 = 5, DPAD = 6, Y = 7, X = 8, B = 9, A = 10,
            VIEW = 11, HOME = 12, MENU = 13, COUNT = 14;
    /** Controller button of each piece (0: triggers, the D-pad and PRO2SIR are handled apart). */
    static final int[] FLAG = {0, ControllerPacket.LB_FLAG, 0, ControllerPacket.RB_FLAG,
            ControllerPacket.LS_CLK_FLAG, ControllerPacket.RS_CLK_FLAG, 0,
            ControllerPacket.Y_FLAG, ControllerPacket.X_FLAG, ControllerPacket.B_FLAG, ControllerPacket.A_FLAG,
            ControllerPacket.BACK_FLAG, 0, ControllerPacket.PLAY_FLAG};
    static final float DEADZONE = .10f, STICK_RANGE = 48, DPAD_EDGE = .35f, FACE_HIT = 40;

    final float[] cx = new float[COUNT], cy = new float[COUNT], hw = new float[COUNT], hh = new float[COUNT];
    float w, h;

    static boolean round(int p) {
        return p == L3 || p == R3 || p == VIEW || p == MENU || (p >= Y && p <= A);
    }

    private void set(int p, float x, float y, float halfW, float halfH) {
        cx[p] = x;
        cy[p] = y;
        hw[p] = halfW;
        hh[p] = halfH;
    }

    /** Places every piece for a w×h area; inL/inR keep the side pieces off a camera cutout. */
    void layout(float w, float h, float inL, float inR) {
        this.w = w;
        this.h = h;
        float l = inL, r = w - inR;
        set(LT, l + 74, 37, 58, 21);
        set(LB, l + 74, 89, 58, 21);
        set(RT, r - 74, 37, 58, 21);
        set(RB, r - 74, 89, 58, 21);
        set(L3, l + 38, 146, 22, 22);
        set(R3, r - 38, 146, 22, 22);
        set(DPAD, l + 100, h - 178, 66, 66);
        set(Y, r - 100, h - 232, 28, 28);
        set(X, r - 154, h - 178, 28, 28);
        set(B, r - 46, h - 178, 28, 28);
        set(A, r - 100, h - 124, 28, 28);
        set(VIEW, w / 2 - 72, h - 30, 20, 20);
        set(HOME, w / 2, h - 30, 30, 20);
        set(MENU, w / 2 + 72, h - 30, 20, 20);
    }

    /**
     * Pieces under a finger, as a bit mask (1 << piece). minHalf: half of the smallest touch area (48 dp) in units.
     * Face buttons reach a bit past their disc and overlap their neighbours, so one finger between A and B presses both.
     */
    int hit(float x, float y, float minHalf) {
        int face = 0;
        for (int p = Y; p <= A; p++) {
            float r = Math.max(FACE_HIT, minHalf), dx = x - cx[p], dy = y - cy[p];
            if (dx * dx + dy * dy <= r * r) face |= 1 << p;
        }
        if (face != 0) return face;
        for (int p = 0; p < COUNT; p++) {
            if (p >= Y && p <= A) continue;
            float dx = x - cx[p], dy = y - cy[p];
            if (round(p)) {
                float r = Math.max(hw[p] + 4, minHalf);
                if (dx * dx + dy * dy <= r * r) return 1 << p;
            } else if (Math.abs(dx) <= Math.max(hw[p] + 4, minHalf) && Math.abs(dy) <= Math.max(hh[p] + 3, minHalf)) {
                return 1 << p;
            }
        }
        return 0;
    }

    /** Controller buttons for the pieces one finger holds; on the D-pad the arm comes from where the finger is. */
    int buttons(int pieces, float x, float y) {
        int f = 0;
        for (int p = 0; p < COUNT; p++) if ((pieces & (1 << p)) != 0) f |= FLAG[p];
        if ((pieces & (1 << DPAD)) != 0) {
            float dx = (x - cx[DPAD]) / hw[DPAD], dy = (y - cy[DPAD]) / hh[DPAD];
            if (dx < -DPAD_EDGE) f |= ControllerPacket.LEFT_FLAG;
            if (dx > DPAD_EDGE) f |= ControllerPacket.RIGHT_FLAG;
            if (dy < -DPAD_EDGE) f |= ControllerPacket.UP_FLAG;
            if (dy > DPAD_EDGE) f |= ControllerPacket.DOWN_FLAG;
        }
        return f;
    }

    /** -1..1 to the controller's -32768..32767. */
    static short axis(float v) {
        return (short) Math.max(-32768, Math.min(32767, Math.round(v * 32767)));
    }

    /**
     * Floating stick: (dx, dy) is the finger from where it first touched (screen y grows down). Radial dead zone of
     * 10 %, the rest rescaled, saturated at the range. Writes x, y (up = positive, as a controller) into out.
     */
    static void stick(float dx, float dy, float range, short[] out, int at) {
        float d = (float) Math.hypot(dx, dy), r = d / range;
        if (r <= DEADZONE) {
            out[at] = 0;
            out[at + 1] = 0;
            return;
        }
        float m = Math.min(1, (r - DEADZONE) / (1 - DEADZONE));
        out[at] = axis(dx / d * m);
        out[at + 1] = axis(-dy / d * m);
    }
}

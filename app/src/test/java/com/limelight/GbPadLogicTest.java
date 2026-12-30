package com.limelight;

import static org.junit.Assert.assertEquals;

import com.limelight.nvstream.input.ControllerPacket;

import org.junit.Test;

public class GbPadLogicTest {
    private static final float MIN = 24; // half of 48 dp at size M

    private static GbPadLogic pad() {
        GbPadLogic p = new GbPadLogic();
        p.layout(960, 440, 0, 0);
        return p;
    }

    private static short[] stick(float dx, float dy) {
        short[] out = new short[2];
        GbPadLogic.stick(dx, dy, GbPadLogic.STICK_RANGE, out, 0);
        return out;
    }

    @Test
    public void stickDeadZoneIsTenPercent() {
        short[] s = stick(5.5f, 0); // under 10 % of 56
        assertEquals(0, s[0]);
        assertEquals(0, s[1]);
        s = stick(0, -5.5f);
        assertEquals(0, s[1]);
    }

    @Test
    public void stickSaturatesOutsideTheRange() {
        assertEquals(32767, stick(56, 0)[0]);
        assertEquals(32767, stick(300, 0)[0]); // finger slid far past the ring
        assertEquals(-32767, stick(-300, 0)[0]);
    }

    @Test
    public void stickUpIsPositiveLikeAController() {
        short[] s = stick(0, -56); // finger moved up the screen
        assertEquals(0, s[0]);
        assertEquals(32767, s[1]);
        assertEquals(-32767, stick(0, 56)[1]);
    }

    @Test
    public void stickRescalesPastTheDeadZone() {
        // halfway between the dead zone and the edge -> half the travel
        short[] s = stick(56 * .55f, 0);
        assertEquals(16384, s[0], 2);
    }

    @Test
    public void stickReachIsTheLinks() {
        assertEquals(56, GbPadLogic.STICK_RANGE, 0); // site/app.js: half the 112-unit ring
    }

    @Test
    public void triggerLikeTheLink() { // the same cases as site/test/vpad.test.mjs
        assertEquals(.7f, GbPadLogic.trigger(0, 42), 1e-6);
        assertEquals(1, GbPadLogic.trigger(42 * .45f, 42), 1e-6);
        assertEquals(1, GbPadLogic.trigger(500, 42), 1e-6);
        assertEquals(.1f, GbPadLogic.trigger(-500, 42), 1e-6);
        assertEquals(.5f, GbPadLogic.trigger(-42 * .3f, 42), 1e-6); // up a bit: less
    }

    @Test
    public void scaleKeepsPiecesBigButTheLayoutFits() {
        assertEquals(1, GbPadLogic.scale(1, 440), 1e-6);
        assertEquals(1, GbPadLogic.scale(1, 600), 1e-6); // tall screens don't grow it
        assertEquals(.9f, GbPadLogic.scale(1, 360), 1e-6); // 360 dp: 90 %, not 82 %
        assertEquals(320 / 384f, GbPadLogic.scale(1, 320), 1e-6); // very short: only as small as the layout needs
        assertEquals(360 / 384f, GbPadLogic.scale(1.15f, 360), 1e-6); // Grande on 360 dp: limited so nothing touches
    }

    // drawn shapes in units: round pieces are circles, the rest rectangles, the D-pad its two arms
    private static float[][] shapes(GbPadLogic p, int piece) {
        float x = p.cx[piece], y = p.cy[piece];
        if (piece == GbPadLogic.DPAD) return new float[][]{{x - 22, y - 66, x + 22, y + 66}, {x - 66, y - 22, x + 66, y + 22}};
        if (GbPadLogic.round(piece)) return new float[][]{{x, y, p.hw[piece]}};
        return new float[][]{{x - p.hw[piece], y - p.hh[piece], x + p.hw[piece], y + p.hh[piece]}};
    }

    private static float gap(float[] a, float[] b) {
        if (a.length == 3 && b.length == 3) return (float) Math.hypot(a[0] - b[0], a[1] - b[1]) - a[2] - b[2];
        if (a.length == 3) return gap(b, a);
        if (b.length == 3) { // rectangle a, circle b
            float dx = Math.max(Math.max(a[0] - b[0], 0), b[0] - a[2]), dy = Math.max(Math.max(a[1] - b[1], 0), b[1] - a[3]);
            return (float) Math.hypot(dx, dy) - b[2];
        }
        return Math.max(Math.max(a[0] - b[2], b[0] - a[2]), Math.max(a[1] - b[3], b[1] - a[3]));
    }

    @Test
    public void noPiecesTouchOnShortScreensAtAnySize() {
        float[] sizes = {.85f, 1, 1.15f}, heights = {320, 360, 393, 412, 440, 500};
        for (float size : sizes) for (float hDp : heights) {
            float k = GbPadLogic.scale(size, hDp);
            GbPadLogic p = new GbPadLogic();
            p.guide = true;
            p.layout(hDp * 2.1f / k, hDp / k, 0, 0); // a 19:9 phone lying down
            for (int a = 0; a < GbPadLogic.COUNT; a++) for (int b = a + 1; b < GbPadLogic.COUNT; b++)
                for (float[] sa : shapes(p, a)) for (float[] sb : shapes(p, b))
                    if (gap(sa, sb) < 4) throw new AssertionError("pieces " + a + " and " + b + " touch at size " + size + ", " + hDp + " dp");
        }
    }

    @Test
    public void xboxButtonOnlyWhenOn() {
        GbPadLogic p = pad();
        float x = p.cx[GbPadLogic.GUIDE], y = p.cy[GbPadLogic.GUIDE];
        assertEquals(0, p.hit(x, y, MIN)); // off: a stick's place
        p.guide = true;
        assertEquals(1 << GbPadLogic.GUIDE, p.hit(x, y, MIN));
        assertEquals(ControllerPacket.SPECIAL_BUTTON_FLAG, p.buttons(1 << GbPadLogic.GUIDE, x, y));
        assertEquals(1 << GbPadLogic.HOME, p.hit(480, 410, MIN)); // PRO2SIR below it still answers
    }

    @Test
    public void stickDiagonalKeepsItsLength() {
        short[] s = stick(100, -100);
        assertEquals(23170, s[0], 2); // 32767 / sqrt(2)
        assertEquals(23170, s[1], 2);
    }

    @Test
    public void axisNeverOverflows() {
        assertEquals(32767, GbPadLogic.axis(2));
        assertEquals(-32768, GbPadLogic.axis(-2));
    }

    @Test
    public void faceButtonsAtTheirCentres() {
        GbPadLogic p = pad();
        int[] faces = {GbPadLogic.A, GbPadLogic.B, GbPadLogic.X, GbPadLogic.Y};
        int[] flags = {ControllerPacket.A_FLAG, ControllerPacket.B_FLAG, ControllerPacket.X_FLAG, ControllerPacket.Y_FLAG};
        for (int i = 0; i < 4; i++) {
            int m = p.hit(p.cx[faces[i]], p.cy[faces[i]], MIN);
            assertEquals(1 << faces[i], m);
            assertEquals(flags[i], p.buttons(m, p.cx[faces[i]], p.cy[faces[i]]));
        }
    }

    @Test
    public void oneFingerBetweenAAndBPressesBoth() {
        GbPadLogic p = pad();
        float x = (p.cx[GbPadLogic.A] + p.cx[GbPadLogic.B]) / 2, y = (p.cy[GbPadLogic.A] + p.cy[GbPadLogic.B]) / 2;
        int m = p.hit(x, y, MIN);
        assertEquals(ControllerPacket.A_FLAG | ControllerPacket.B_FLAG, p.buttons(m, x, y));
    }

    @Test
    public void dpadArmsAndDiagonals() {
        GbPadLogic p = pad();
        float x = p.cx[GbPadLogic.DPAD], y = p.cy[GbPadLogic.DPAD];
        assertEquals(1 << GbPadLogic.DPAD, p.hit(x, y, MIN));
        int d = 1 << GbPadLogic.DPAD;
        assertEquals(0, p.buttons(d, x, y)); // centre: nothing
        assertEquals(ControllerPacket.UP_FLAG, p.buttons(d, x, y - 50));
        assertEquals(ControllerPacket.RIGHT_FLAG, p.buttons(d, x + 50, y));
        assertEquals(ControllerPacket.DOWN_FLAG | ControllerPacket.LEFT_FLAG, p.buttons(d, x - 50, y + 50));
    }

    @Test
    public void shouldersTriggersAndMiddleRow() {
        GbPadLogic p = pad();
        assertEquals(1 << GbPadLogic.LT, p.hit(p.cx[GbPadLogic.LT], p.cy[GbPadLogic.LT], MIN));
        assertEquals(1 << GbPadLogic.RB, p.hit(p.cx[GbPadLogic.RB], p.cy[GbPadLogic.RB], MIN));
        assertEquals(ControllerPacket.LB_FLAG, p.buttons(1 << GbPadLogic.LB, 0, 0));
        assertEquals(ControllerPacket.LS_CLK_FLAG, p.buttons(1 << GbPadLogic.L3, 0, 0));
        assertEquals(ControllerPacket.RS_CLK_FLAG, p.buttons(1 << GbPadLogic.R3, 0, 0));
        assertEquals(ControllerPacket.BACK_FLAG, p.buttons(1 << GbPadLogic.VIEW, 0, 0));
        assertEquals(ControllerPacket.PLAY_FLAG, p.buttons(1 << GbPadLogic.MENU, 0, 0));
        assertEquals(1 << GbPadLogic.HOME, p.hit(480, 410, MIN));
        assertEquals(0, p.buttons(1 << GbPadLogic.HOME, 480, 410)); // PRO2SIR opens the menu, never goes to the PC
    }

    @Test
    public void touchAreasAreAtLeast48dp() {
        GbPadLogic p = pad();
        // 23 units off the centre of the 40-unit View button still hits it (48 dp area)
        assertEquals(1 << GbPadLogic.VIEW, p.hit(p.cx[GbPadLogic.VIEW], p.cy[GbPadLogic.VIEW] - 23, MIN));
        // on a small screen the units shrink, so the minimum in units grows
        assertEquals(1 << GbPadLogic.L3, p.hit(p.cx[GbPadLogic.L3] + 28, p.cy[GbPadLogic.L3], 29));
    }

    @Test
    public void freeAreasAreForTheFloatingSticks() {
        GbPadLogic p = pad();
        assertEquals(0, p.hit(300, 250, MIN)); // left half, between the D-pad and the middle
        assertEquals(0, p.hit(650, 250, MIN)); // right side, away from the buttons
        assertEquals(0, p.hit(480, 200, MIN)); // middle of the screen
    }

    @Test
    public void cutoutPushesTheSidePiecesIn() {
        GbPadLogic p = new GbPadLogic();
        p.layout(960, 440, 30, 20);
        assertEquals(130, p.cx[GbPadLogic.DPAD], 0.01);
        assertEquals(960 - 20 - 46, p.cx[GbPadLogic.B], 0.01);
        assertEquals(480, p.cx[GbPadLogic.HOME], 0.01);
    }
}

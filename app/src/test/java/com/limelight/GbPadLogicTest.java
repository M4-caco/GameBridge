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
        short[] s = stick(4.7f, 0); // under 10 % of 48
        assertEquals(0, s[0]);
        assertEquals(0, s[1]);
        s = stick(0, -4.7f);
        assertEquals(0, s[1]);
    }

    @Test
    public void stickSaturatesOutsideTheRange() {
        assertEquals(32767, stick(48, 0)[0]);
        assertEquals(32767, stick(300, 0)[0]); // finger slid far past the ring
        assertEquals(-32767, stick(-300, 0)[0]);
    }

    @Test
    public void stickUpIsPositiveLikeAController() {
        short[] s = stick(0, -48); // finger moved up the screen
        assertEquals(0, s[0]);
        assertEquals(32767, s[1]);
        assertEquals(-32767, stick(0, 48)[1]);
    }

    @Test
    public void stickRescalesPastTheDeadZone() {
        // halfway between the dead zone and the edge -> half the travel
        short[] s = stick(48 * .55f, 0);
        assertEquals(16384, s[0], 2);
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

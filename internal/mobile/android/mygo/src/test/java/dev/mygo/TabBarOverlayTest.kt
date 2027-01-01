package dev.mygo

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Test

class TabBarOverlayTest {
    @Test fun tabBarOverlapVisibleAndHidden() {
        assertEquals(278, tabBarOverlap(278, booleanArrayOf(false), 0))
        assertEquals(0, tabBarOverlap(278, booleanArrayOf(true), 0))
        assertEquals(0, tabBarOverlap(0, booleanArrayOf(false), 0))
        assertEquals(0, tabBarOverlap(278, booleanArrayOf(false), -1))
        assertEquals(0, tabBarOverlap(278, booleanArrayOf(false), 1))
    }

    @Test fun tabBarOverlapFollowsStackPrefix() {
        // Root (0) shows tabs, pushed (1) hides tabs, deeper (2) inherits hidden tabs.
        val hides = booleanArrayOf(false, true, false)
        assertEquals(278, tabBarOverlap(278, hides, 0))
        assertEquals(0, tabBarOverlap(278, hides, 1))
        assertEquals(0, tabBarOverlap(278, hides, 2))
    }

    @Test fun fullHeightWindowReportsOverlaidTabBarAsBottomInset() {
        // Surface stays full height (below = 0) under toolbar (y = 200);
        // bottom inset switches between tab bar height (278) and system bar (63)
        // without changing window height.
        assertArrayEquals(
            intArrayOf(0, 0, 278, 0, 0),
            coveredInsets(
                rootW = 1080, rootH = 2400,
                x = 0, y = 200, w = 1080, h = 2200,
                barTop = 100, barLeft = 0, barBottom = 63, barRight = 0,
                imeBottom = 0, tabBarBottom = 278, held = false,
            ),
        )
        assertArrayEquals(
            intArrayOf(0, 0, 63, 0, 0),
            coveredInsets(
                rootW = 1080, rootH = 2400,
                x = 0, y = 200, w = 1080, h = 2200,
                barTop = 100, barLeft = 0, barBottom = 63, barRight = 0,
                imeBottom = 0, tabBarBottom = 0, held = false,
            ),
        )
    }

    @Test fun zOnTopWindowWithBottomMarginDoesNotDoublePad() {
        // SurfaceWindow with zOnTop adds bottomMargin = tabBarBottom (278),
        // leaving below = 278 so covered bottom is 0 and IME subtracts below.
        assertArrayEquals(
            intArrayOf(0, 0, 0, 0, 622),
            coveredInsets(
                rootW = 1080, rootH = 2400,
                x = 0, y = 200, w = 1080, h = 1922,
                barTop = 100, barLeft = 0, barBottom = 63, barRight = 0,
                imeBottom = 900, tabBarBottom = 278, held = false,
            ),
        )
    }

    @Test fun softKeyboardAndLandscapeInsetsCombineWithTabBar() {
        // Portrait with IME open over full-height tab window.
        assertArrayEquals(
            intArrayOf(0, 0, 278, 0, 900),
            coveredInsets(
                rootW = 1080, rootH = 2400,
                x = 0, y = 200, w = 1080, h = 2200,
                barTop = 100, barLeft = 0, barBottom = 63, barRight = 0,
                imeBottom = 900, tabBarBottom = 278, held = false,
            ),
        )
        // Landscape with 3-button nav on right and cutout on left.
        assertArrayEquals(
            intArrayOf(0, 96, 215, 126, 0),
            coveredInsets(
                rootW = 2400, rootH = 1080,
                x = 0, y = 168, w = 2400, h = 912,
                barTop = 72, barLeft = 96, barBottom = 0, barRight = 126,
                imeBottom = 0, tabBarBottom = 215, held = false,
            ),
        )
    }

    @Test fun heldChildIgnoresTabBarAndSystemBars() {
        assertArrayEquals(
            intArrayOf(0, 0, 0, 0, 500),
            coveredInsets(
                rootW = 1080, rootH = 2400,
                x = 0, y = 300, w = 1080, h = 1700,
                barTop = 100, barLeft = 0, barBottom = 63, barRight = 0,
                imeBottom = 900, tabBarBottom = 278, held = true,
            ),
        )
    }
}

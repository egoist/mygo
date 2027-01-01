package dev.mygo

import androidx.core.view.WindowInsetsCompat
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Test

class TabBarInsetsTest {
    @Test fun insetTypesIncludeSystemBarsAndCutoutAndExcludeIme() {
        val bars = WindowInsetsCompat.Type.systemBars()
        val cutout = WindowInsetsCompat.Type.displayCutout()
        val ime = WindowInsetsCompat.Type.ime()
        assertEquals(bars, TAB_BAR_INSET_TYPES and bars)
        assertEquals(cutout, TAB_BAR_INSET_TYPES and cutout)
        assertEquals(0, TAB_BAR_INSET_TYPES and ime)
    }

    @Test fun portraitAddsOnlyBottomInsetAndPreservesInitialPadding() {
        assertArrayEquals(
            intArrayOf(8, 12, 10, 6 + 63),
            tabBarPadding(
                baseStart = 8,
                baseTop = 12,
                baseEnd = 10,
                baseBottom = 6,
                insetLeft = 0,
                insetRight = 0,
                insetBottom = 63,
                rtl = false,
            ),
        )
    }

    @Test fun landscapeLtrAppliesSideInsetsToStartAndEnd() {
        assertArrayEquals(
            intArrayOf(8 + 96, 12, 10 + 126, 6),
            tabBarPadding(
                baseStart = 8,
                baseTop = 12,
                baseEnd = 10,
                baseBottom = 6,
                insetLeft = 96,
                insetRight = 126,
                insetBottom = 0,
                rtl = false,
            ),
        )
    }

    @Test fun landscapeRtlMapsRightInsetToStartAndLeftInsetToEnd() {
        assertArrayEquals(
            intArrayOf(8 + 126, 12, 10 + 96, 6),
            tabBarPadding(
                baseStart = 8,
                baseTop = 12,
                baseEnd = 10,
                baseBottom = 6,
                insetLeft = 96,
                insetRight = 126,
                insetBottom = 0,
                rtl = true,
            ),
        )
    }

    @Test fun zeroInsetsPreserveInitialPadding() {
        assertArrayEquals(
            intArrayOf(4, 8, 12, 16),
            tabBarPadding(
                baseStart = 4,
                baseTop = 8,
                baseEnd = 12,
                baseBottom = 16,
                insetLeft = 0,
                insetRight = 0,
                insetBottom = 0,
                rtl = false,
            ),
        )
    }
}

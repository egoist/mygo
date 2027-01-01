package dev.mygo

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PluginViewTest {
    private val slop = 20f
    private val rest = 400L

    private fun drag(scrolls: Boolean = true) = ScrollDrag(slop, rest).apply { down(100f, 100f, 1000, scrolls) }

    @Test
    fun scrollsByADragUpOrDown() {
        for (y in listOf(60f, 140f)) {
            val d = drag()
            assertFalse(d.takes(100f, 110f, 1010)) // within the slop
            assertTrue(d.possible)
            assertTrue(d.takes(110f, y, 1030))
            assertFalse(d.possible)
            assertFalse("taken once", d.takes(110f, y, 1040))
        }
    }

    @Test
    fun leavesTheViewTheRest() {
        val sideways = drag()
        assertFalse(sideways.takes(140f, 110f, 1030))
        assertFalse("the view's to the end", sideways.takes(140f, 300f, 1050))

        val rested = drag()
        assertFalse(rested.takes(100f, 101f, 1000 + rest + 1))
        assertFalse(rested.takes(100f, 300f, 1000 + rest + 20))

        // The finger rested with no event until it moved.
        assertFalse(drag().takes(100f, 300f, 1000 + rest + 1))

        assertFalse("nothing scrolls there", drag(scrolls = false).takes(100f, 300f, 1030))

        val two = drag()
        two.leave() // a second finger
        assertFalse(two.takes(100f, 300f, 1030))
    }

    @Test
    fun sizes() {
        // A size in DIPs made of whole pixels comes back as them, whatever
        // the density: text wraps for want of one.
        for (density in listOf(1.0, 1.5, 2.0, 2.625, 2.75, 3.5)) {
            for (px in 1..2000) assertEquals(px, pixelsWithin((px / density).toFloat().toDouble(), density))
        }
        assertEquals(262, pixelsWithin(100.0, 2.625))

        assertEquals("a rounding away", 101, fitted(100, 101))
        assertEquals(101, fitted(102, 101))
        assertEquals("cut", 60, fitted(60, 101))
        assertEquals("stretched", 300, fitted(300, 101))
        assertEquals("none of its own", 50, fitted(50, 0))
    }
}

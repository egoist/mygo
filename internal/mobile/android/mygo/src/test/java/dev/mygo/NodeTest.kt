package dev.mygo

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class NodeTest {
    private fun node(id: Long, x: Double, y: Double, w: Double, h: Double) =
        Node(id, 0, 2, "node $id", "", "", x, y, w, h, 0, 1)

    // A group with two buttons in it, at twice the density: the finger of
    // TalkBack's touch exploration finds the button it is on, not the group.
    private val nodes = listOf(
        node(1, 0.0, 0.0, 200.0, 100.0),
        node(2, 10.0, 10.0, 50.0, 30.0),
        node(3, 70.0, 10.0, 50.0, 30.0),
    )

    @Test fun innermostElementUnderTheFinger() {
        assertEquals(3L, Node.at(nodes, 150f, 40f, 2.0)?.id)
        assertEquals(2L, Node.at(nodes, 20f, 20f, 2.0)?.id)
    }

    @Test fun groupAroundTheElements() {
        assertEquals(1L, Node.at(nodes, 300f, 150f, 2.0)?.id)
    }

    @Test fun noElementOutside() {
        assertNull(Node.at(nodes, 500f, 40f, 2.0))
    }
}

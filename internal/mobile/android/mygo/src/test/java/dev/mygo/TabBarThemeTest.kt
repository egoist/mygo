package dev.mygo

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TabBarThemeTest {
    @Test fun populateReplaysItemsUpdatedTitlesBadgesAndSelectionInOrder() {
        val state = TabBarState<String>()
        assertEquals(0, state.add("Home", "home.png"))
        assertEquals(1, state.add("Search", null))
        assertEquals(2, state.add("Profile", "profile.png"))
        state.setTitle(1, "Explore")
        state.setBadge(0, "3")
        state.setBadge(1, "New")
        state.setBadge(2, "9")
        state.setBadge(2, "") // cleared badge must not be reapplied
        state.selected = 2

        val events = ArrayList<String>()
        state.populate(
            addItem = { i, title, icon -> events.add("item:$i:$title:${icon ?: "none"}") },
            applyBadge = { i, badge -> events.add("badge:$i:$badge") },
            selectItem = { i -> events.add("select:$i") },
        )

        assertEquals(
            listOf(
                "item:0:Home:home.png",
                "item:1:Explore:none",
                "item:2:Profile:profile.png",
                "badge:0:3",
                "badge:1:New",
                "select:2",
            ),
            events,
        )
    }

    @Test fun populateIsRepeatableAcrossMultipleThemeSwitches() {
        val state = TabBarState<String>()
        state.add("Feed", "feed.png")
        state.add("Inbox", "inbox.png")
        state.setBadge(1, "12")
        state.selected = 1

        fun snapshot(): List<String> {
            val out = ArrayList<String>()
            state.populate(
                addItem = { i, title, icon -> out.add("item:$i:$title:$icon") },
                applyBadge = { i, badge -> out.add("badge:$i:$badge") },
                selectItem = { i -> out.add("select:$i") },
            )
            return out
        }

        val first = snapshot()
        val second = snapshot()
        assertEquals(first, second)
        assertEquals(
            listOf("item:0:Feed:feed.png", "item:1:Inbox:inbox.png", "badge:1:12", "select:1"),
            second,
        )
    }

    @Test fun populateSkipsSelectionWhenEmptyOrOutOfRange() {
        val empty = TabBarState<String>()
        val events = ArrayList<String>()
        empty.populate(
            addItem = { i, title, _ -> events.add("item:$i:$title") },
            applyBadge = { i, badge -> events.add("badge:$i:$badge") },
            selectItem = { i -> events.add("select:$i") },
        )
        assertTrue(events.isEmpty())

        empty.setTitle(0, "Ignored")
        empty.add("Only", null)
        empty.selected = 5
        empty.populate(
            addItem = { i, title, _ -> events.add("item:$i:$title") },
            applyBadge = { i, badge -> events.add("badge:$i:$badge") },
            selectItem = { i -> events.add("select:$i") },
        )
        assertEquals(listOf("item:0:Only"), events)
    }

    @Test fun effectiveHeightRetainsLastMeasuredHeightUntilRebuiltBarLaysOut() {
        val state = TabBarState<String>()
        assertEquals(0, state.effectiveHeight(0))

        state.rememberHeight(278)
        assertEquals(278, state.effectiveHeight(0))
        assertEquals(278, state.effectiveHeight(278))

        // Unmeasured intermediate rebuilds must not erase the last valid height.
        state.rememberHeight(0)
        assertEquals(278, state.effectiveHeight(0))

        // Once the rebuilt bar lays out (e.g. under a new fontScale), the new height wins.
        assertEquals(296, state.effectiveHeight(296))
        state.rememberHeight(296)
        assertEquals(296, state.effectiveHeight(0))
    }
}

// The navigation of phones on Android: each window in a page of a stack,
// whose pages above the first have a toolbar with a back arrow and the
// window's title, and bars of tabs (Material's bottom navigation), a
// stack in each tab, all in the root view, the one shown last in front.
// A window's router may show its pages as a stack of its own (SetStack):
// the window's toolbar then shows the title of the page shown, with a back
// arrow past the first, and the router moves the pages, as Android's apps
// move theirs.

package dev.mygo

import android.app.Activity
import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.drawable.BitmapDrawable
import android.os.Build
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.ViewConfiguration
import android.view.ViewGroup
import android.view.ViewOutlineProvider
import android.widget.FrameLayout
import android.widget.LinearLayout
import androidx.activity.OnBackPressedCallback
import androidx.appcompat.view.ContextThemeWrapper
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import com.google.android.material.bottomnavigation.BottomNavigationView
import com.google.android.material.bottomsheet.BottomSheetBehavior
import com.google.android.material.bottomsheet.BottomSheetDialog
import com.google.android.material.bottomsheet.BottomSheetDragHandleView
import com.google.android.material.appbar.MaterialToolbar
import com.google.android.material.color.DynamicColors
import com.google.android.material.shape.CornerFamily
import com.google.android.material.shape.MaterialShapeDrawable
import com.google.android.material.shape.ShapeAppearanceModel

object Navigation {
    /** A window's page in a stack: its toolbar, when it has one, over it. */
    class Page(val window: HostWindow, var toolbar: Bar?, val view: LinearLayout, var hideTabsWhenPushed: Boolean = false)

    /**
     * A page's toolbar. It reaches under the status bar, and under the
     * navigation bar or a cutout at a side (in landscape), padded by their
     * room, and keeps its own height (Material's 64dp) below the status
     * bar. A toolbar's least height counts its padding, and only that least
     * height makes room for its title's margins: a padding eating it cut the
     * title. (The least height stays: the toolbar aligns its buttons to it.)
     */
    class Bar(context: Context) : MaterialToolbar(context) {
        fun inset(b: androidx.core.graphics.Insets) = setPadding(b.left, b.top, b.right, 0)

        override fun onMeasure(widthSpec: Int, heightSpec: Int) {
            super.onMeasure(widthSpec, heightSpec)
            val least = minimumHeight + paddingTop + paddingBottom
            if (measuredHeight in 1 until least) setMeasuredDimension(measuredWidth, resolveSize(least, heightSpec))
        }
    }

    /** A stack of pages: the first is the window it shows, the others pushed over it. */
    class Stack(context: Context) : FrameLayout(context) {
        val pages = ArrayList<Page>()
        var tabs: Tabs? = null
        var barAtRoot = ""
    }

    /**
     * A bar of tabs, a stack in each. The bar overlays the bottom of
     * full-height content rather than shrinking it in a LinearLayout, so
     * hiding or showing the bar never resizes the active SurfaceView or
     * recreates its EGL surface (which flashed black on HideTabs transitions).
     */
    class Tabs(context: Context, val id: Long) : FrameLayout(context) {
        val content = FrameLayout(context)
        val stacks = ArrayList<Stack>()
        internal val state = TabBarState<Bitmap>()
        var bar: BottomNavigationView = createBar()
            private set
        private var barStart = bar.paddingStart
        private var barTop = bar.paddingTop
        private var barEnd = bar.paddingEnd
        private var barBottom = bar.paddingBottom
        var selected: Int
            get() = state.selected
            set(value) { state.selected = value }
        val barHeight: Int
            get() = state.effectiveHeight(bar.height)

        init {
            addView(content, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
            configureBar(bar)
            addView(bar, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.WRAP_CONTENT, Gravity.BOTTOM))
        }

        private fun createBar(): BottomNavigationView = object : BottomNavigationView(material(context)) {
            override fun onTouchEvent(event: MotionEvent): Boolean {
                super.onTouchEvent(event)
                return true
            }
        }.apply {
            labelVisibilityMode = BottomNavigationView.LABEL_VISIBILITY_LABELED
        }

        private fun configureBar(v: BottomNavigationView) {
            // Material's BottomNavigationView pads itself with the deprecated
            // systemWindowInset* in its constructor, which includes the IME
            // under edge-to-edge adjustResize and lifts the tab bar above the
            // soft keyboard. Apply only system bars and display cutouts so the
            // bar stays at the bottom behind the keyboard while HostWindow
            // reports the IME overlap to Go.
            ViewCompat.setOnApplyWindowInsetsListener(v) { _, insets ->
                if (bar === v) insetBar(insets.getInsets(TAB_BAR_INSET_TYPES))
                insets
            }
            v.addOnLayoutChangeListener { _, _, top, _, bottom, _, oldTop, _, oldBottom ->
                if (bar !== v) return@addOnLayoutChangeListener
                val h = bottom - top
                state.rememberHeight(h)
                if (h != oldBottom - oldTop) {
                    for (s in stacks) for (p in s.pages) p.window.reportSize()
                    v.post { if (bar === v) for (s in stacks) for (p in s.pages) p.window.insetsChanged() }
                }
            }
            v.setOnItemSelectedListener { item ->
                if (bar !== v) return@setOnItemSelectedListener false
                val i = item.itemId
                if (i != selected) {
                    select(i)
                    Go.send(Event.tabSelected(id, i.toLong()))
                }
                true
            }
        }

        private fun bindItem(target: BottomNavigationView, index: Int, title: String, icon: Bitmap?) {
            val item = target.menu.add(0, index, index, title)
            if (icon != null) {
                item.icon = BitmapDrawable(context.resources, icon)
            }
        }

        fun addItem(title: String, icon: Bitmap?) {
            val i = state.add(title, icon)
            bindItem(bar, i, title, icon)
        }

        fun setItemTitle(i: Int, title: String) {
            state.setTitle(i, title)
            bar.menu.findItem(i)?.title = title
        }

        fun setBadge(i: Int, badge: String) {
            state.setBadge(i, badge)
            applyTabBadge(bar, i, badge)
        }

        /**
         * Recreates [bar] in a fresh Material DayNight wrapper so its surface,
         * icon tint, labels, active indicator, badges, and text sizing follow
         * light/dark and font scale changes without recreating the Activity.
         */
        fun rebuildBar() {
            val old = bar
            state.rememberHeight(old.height)
            val at = indexOfChild(old)
            val lp = old.layoutParams ?: LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.WRAP_CONTENT, Gravity.BOTTOM)
            val vis = old.visibility

            val fresh = createBar()
            barStart = fresh.paddingStart
            barTop = fresh.paddingTop
            barEnd = fresh.paddingEnd
            barBottom = fresh.paddingBottom
            fresh.visibility = vis

            state.populate(
                addItem = { index, title, icon -> bindItem(fresh, index, title, icon) },
                applyBadge = { index, badge -> applyTabBadge(fresh, index, badge) },
                selectItem = { index -> fresh.selectedItemId = index },
            )

            removeView(old)
            bar = fresh
            configureBar(fresh)
            if (at >= 0) addView(fresh, at, lp) else addView(fresh, lp)
            stacks.getOrNull(selected)?.pages?.lastOrNull()?.window?.let { tint(it) }
            ViewCompat.requestApplyInsets(fresh)
        }

        fun insetBar(b: Insets) {
            val p = tabBarPadding(
                barStart, barTop, barEnd, barBottom,
                b.left, b.right, b.bottom,
                rtl = bar.layoutDirection == View.LAYOUT_DIRECTION_RTL,
            )
            if (bar.paddingStart != p[0] || bar.paddingTop != p[1] || bar.paddingEnd != p[2] || bar.paddingBottom != p[3]) {
                bar.setPaddingRelative(p[0], p[1], p[2], p[3])
            }
        }

        fun select(i: Int) {
            if (i !in stacks.indices) return
            selected = i
            stacks[i].pages.lastOrNull()?.window?.let { tint(it) }
            for ((k, s) in stacks.withIndex()) s.visibility = if (k == i) View.VISIBLE else View.GONE
            if (bar.selectedItemId != i) bar.selectedItemId = i
            updateTabsVisibility(this)
            for (p in stacks[i].pages) p.window.insetsChanged()
            HostImpl.updateBack() // the stack in front changed
        }
    }

    private val stacks = HashMap<Long, Stack>() // by window
    val tabs = HashMap<Long, Tabs>()
    private val sheets = ArrayList<Sheet>()
    private val sheetByWindow = HashMap<Long, Sheet>()
    private val sheetByStack = HashMap<Stack, Sheet>()
    private val root get() = HostImpl.root

    /**
     * The bar of tabs hides while a window in the stack in front asked it to
     * when pushed: as UIKit's hidesBottomBarWhenPushed, until that window
     * goes off the stack, whatever is pushed over it. A page of a router
     * asks for it too: the bar hides while any page of the router's stack
     * in front asked for it. Uses INVISIBLE rather than GONE so toggling it
     * inside the FrameLayout never triggers a relayout and keeps bar.height
     * up to date across configuration changes.
     */
    private fun updateTabsVisibility(t: Tabs) {
        val hide = t.stacks.getOrNull(t.selected)?.pages?.any { hidesTabs(it) } == true
        val visibility = if (hide) View.INVISIBLE else View.VISIBLE
        if (t.bar.visibility != visibility) {
            t.bar.visibility = visibility
            insetsChanged()
        }
    }

    /**
     * How many pixels of w's bottom are covered by its Tabs' overlaid
     * BottomNavigationView, or 0 when w is not in Tabs or hides the bar.
     */
    fun tabBarBottom(w: HostWindow): Int {
        val s = stacks[w.id] ?: return 0
        val t = s.tabs ?: return 0
        val idx = s.pages.indexOfFirst { it.window === w }
        if (idx < 0) return 0
        val pageHides = BooleanArray(s.pages.size) { hidesTabs(s.pages[it]) }
        return tabBarOverlap(t.barHeight, pageHides, idx)
    }

    /**
     * Whether a page hides the bar of tabs: a window pushed with the option,
     * or a page of a router that asked for it.
     */
    private fun hidesTabs(p: Page): Boolean {
        if (p.hideTabsWhenPushed) return true
        return routed[p.window.id]?.hideTabs?.any { it } == true
    }

    /** A context with Material 3's theme, and the wallpaper's colors where the system has them. */
    fun material(context: Context): Context =
        DynamicColors.wrapContextIfAvailable(ContextThemeWrapper(context, com.google.android.material.R.style.Theme_Material3_DayNight_NoActionBar))

    private fun toolbar(w: HostWindow, title: String): Bar {
        val t = Bar(material(w.context))
        t.title = title
        t.setBackgroundColor(if (w.fill != 0) w.fill else HostImpl.themeColor(android.R.attr.colorBackground))
        return t
    }

    /** back gives a toolbar the back arrow, which runs fn, or (null) takes it away. */
    private fun back(t: MaterialToolbar, fn: (() -> Unit)?) {
        if (fn == null) {
            t.navigationIcon = null
            t.setNavigationOnClickListener(null)
            return
        }
        t.setNavigationIcon(androidx.appcompat.R.drawable.abc_ic_ab_back_material)
        t.setNavigationContentDescription(androidx.appcompat.R.string.abc_action_bar_up_description)
        t.setNavigationOnClickListener { fn() }
    }

    private fun page(w: HostWindow, title: String?, back: Boolean): Page {
        (w.view.parent as? ViewGroup)?.removeView(w.view)
        val v = LinearLayout(w.context).apply { orientation = LinearLayout.VERTICAL }
        var toolbar: Bar? = null
        if (title != null) {
            val t = toolbar(w, title)
            if (back) back(t) { pop(w, true) }
            v.addView(t, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT))
            toolbar = t
        }
        v.addView(w.view, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))
        w.view.addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ -> w.reportSize() }
        return Page(w, toolbar, v)
    }

    private fun front(v: View) {
        (v.parent as? ViewGroup)?.let { if (it !== root) it.removeView(v) }
        if (v.parent == null) {
            root.addView(v, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        } else {
            v.bringToFront()
        }
        insetsChanged()
        arrange()
    }

    /**
     * Only what is in front stays on screen: the surfaces of two windows have
     * no order of their own, whatever the order of their views. Not now: Go
     * may be waiting for this call, and a surface going waits for Go.
     */
    private fun arrange() {
        root.post {
            val top = root.childCount - 1
            for (k in 0..top) {
                val v = root.getChildAt(k)
                if (v is Stack || v is Tabs) v.visibility = if (k == top) View.VISIBLE else View.INVISIBLE
            }
        }
    }

    /** show brings a window to the front: its tab, its stack, or a stack of its own. */
    fun show(w: HostWindow) {
        val s = stacks[w.id]
        if (s != null) {
            val t = s.tabs
            if (t != null) {
                t.select(t.stacks.indexOf(s))
                front(t)
            } else {
                front(s)
            }
            return
        }
        val stack = Stack(w.context)
        val p = page(w, null, false)
        stack.pages.add(p)
        stack.addView(p.view, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        stacks[w.id] = stack
        front(stack)
    }

    /** hide takes a window off the screen: its sheet, its stack, or the pages above it in its stack. */
    fun hide(w: HostWindow) {
        sheetByWindow[w.id]?.let { s ->
            closeSheetQuietly(s)
            return
        }
        val s = stacks[w.id] ?: return
        val i = s.pages.indexOfFirst { it.window === w }
        if (i == 0) {
            if (s.tabs == null) {
                root.removeView(s)
                for (p in s.pages) stacks.remove(p.window.id)
                arrange()
            }
        } else if (i > 0) {
            truncate(s, i, false)
        }
    }

    fun forget(w: HostWindow) {
        routed.remove(w.id)
        barItems.remove(w.id)
        val s = stacks.remove(w.id) ?: return
        s.pages.removeAll { it.window === w }
    }

    fun push(w: HostWindow, parent: HostWindow, title: String, animated: Boolean, hideTabs: Boolean) {
        val s = stacks[parent.id] ?: run {
            show(parent)
            stacks[parent.id]!!
        }
        val at = s.pages.indexOfFirst { it.window === parent }
        if (at >= 0 && at < s.pages.size - 1) truncate(s, at + 1, false)
        val below = s.pages.lastOrNull()
        val p = page(w, title, true).apply { hideTabsWhenPushed = hideTabs }
        s.pages.add(p)
        stacks[w.id] = s
        s.addView(p.view, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        s.tabs?.let { updateTabsVisibility(it) }
        insetsChanged()
        tint(w)
        if (animated && s.width > 0) {
            p.view.translationX = s.width.toFloat()
            p.view.animate().translationX(0f).setDuration(250).withEndAction { below?.view?.visibility = View.INVISIBLE }.start()
            below?.view?.animate()?.translationX(-s.width * 0.25f)?.setDuration(250)?.start()
        } else {
            below?.view?.visibility = View.INVISIBLE
        }
    }

    fun pop(w: HostWindow, animated: Boolean) {
        val s = stacks[w.id] ?: return
        val i = s.pages.indexOfFirst { it.window === w }
        if (i > 0) truncate(s, i, animated)
    }

    /** truncate takes the pages from i up off the stack, which tells Go they went. */
    private fun truncate(s: Stack, i: Int, animated: Boolean) {
        val gone = s.pages.subList(i, s.pages.size).toList()
        s.pages.subList(i, s.pages.size).clear()
        val below = s.pages.lastOrNull()
        // A page still sliding in would go on moving the one below aside, and hide it in the end.
        for (p in gone) p.view.animate().cancel()
        below?.view?.animate()?.cancel()
        below?.view?.visibility = View.VISIBLE
        below?.view?.translationX = 0f
        below?.window?.let { tint(it) }
        s.tabs?.let { updateTabsVisibility(it) }
        for ((k, p) in gone.withIndex()) {
            stacks.remove(p.window.id)
            val last = k == gone.size - 1
            if (animated && last && s.width > 0) {
                below?.view?.translationX = -s.width * 0.25f
                below?.view?.animate()?.translationX(0f)?.setDuration(220)?.start()
                p.view.animate().translationX(s.width.toFloat()).setDuration(220).withEndAction { s.removeView(p.view) }.start()
            } else {
                s.removeView(p.view)
            }
            Go.send(Event.popped(p.window.id))
        }
        HostImpl.updateBack()
    }

    /** Whether the window in front can go off its stack. */
    fun canPop(): Boolean {
        for (k in root.childCount - 1 downTo 0) {
            val s = when (val v = root.getChildAt(k)) {
                is Tabs -> v.stacks.getOrNull(v.selected)
                is Stack -> v
                else -> null
            } ?: continue
            return s.pages.size > 1
        }
        return false
    }

    /** back pops the window in front off its stack, and reports whether there was one to pop. */
    fun back(): Boolean {
        for (k in root.childCount - 1 downTo 0) {
            val v = root.getChildAt(k)
            val s = when (v) {
                is Tabs -> v.stacks.getOrNull(v.selected)
                is Stack -> v
                else -> null
            } ?: continue
            if (s.pages.size > 1) {
                pop(s.pages.last().window, true)
                return true
            }
            return false
        }
        return false
    }

    // The pages of routers.

    /** A window's router showing its pages in its stack: how deep, the window's title, and whether the toolbar is the router's. */
    private class Routed(var depth: Int, val title: String, val added: Boolean, var hideTabs: BooleanArray)
    private val routed = HashMap<Long, Routed>()

    /**
     * setStack shows the pages of w's router as a stack: the toolbar shows the
     * title of the page shown, with a back arrow past the first, which takes
     * the router back. No titles take it away. hideTabs tells, per page, that
     * the bar of tabs hides while it shows.
     */
    fun setStack(w: HostWindow, titles: List<String>, hideTabs: BooleanArray) {
        val s = stacks[w.id] ?: return
        val i = s.pages.indexOfFirst { it.window === w }
        if (i < 0) return
        val p = s.pages[i]
        val r = routed[w.id]
        if (titles.isEmpty()) {
            if (r == null) return
            routed.remove(w.id)
            s.tabs?.let { updateTabsVisibility(it) }
            w.insetsChanged()
            val t = p.toolbar ?: return
            if (r.added) {
                p.view.removeView(t)
                p.toolbar = null
            } else {
                t.title = r.title
                arrow(t, w, i)
            }
            return
        }
        var t = p.toolbar
        if (r == null) {
            val added = t == null
            if (t == null) {
                t = toolbar(w, titles.last())
                p.view.addView(t, 0, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT))
                p.toolbar = t
                insetsChanged()
            }
            routed[w.id] = Routed(titles.size, t.title?.toString() ?: "", added, hideTabs)
        }
        routed[w.id]?.depth = titles.size
        routed[w.id]?.hideTabs = hideTabs
        t!!.title = titles.last()
        arrow(t, w, i)
        s.tabs?.let { updateTabsVisibility(it) }
        w.insetsChanged()
    }

    /**
     * arrow gives the toolbar of w, the i-th page of its stack, the back arrow
     * it has: the router's, past its first page, or the stack's, past the first.
     */
    private fun arrow(t: MaterialToolbar, w: HostWindow, i: Int) {
        when {
            (routed[w.id]?.depth ?: 0) > 1 -> back(t) {
                val d = routed[w.id]?.depth ?: 1
                if (d > 1) Go.send(Event.stackPopped(w.id, (d - 1).toLong()))
            }
            i > 0 -> back(t) { pop(w, true) }
            else -> back(t, null)
        }
    }

    /**
     * The system's theme or size of text changed. Toolbars and tab bars take
     * their colors and text sizing from the theme when they are made, so each
     * is made again, in the theme of now, with what the old one showed.
     */
    fun themeChanged() {
        for (s in stacks.values.toSet()) for ((i, p) in s.pages.withIndex()) {
            val old = p.toolbar ?: continue
            val t = toolbar(p.window, old.title?.toString() ?: "")
            arrow(t, p.window, i)
            val at = p.view.indexOfChild(old)
            p.view.removeView(old)
            p.view.addView(t, at, old.layoutParams)
            p.toolbar = t
            barItems[p.window.id]?.let { setBarItems(p.window, it) }
        }
        for (t in tabs.values) t.rebuildBar()
        for (s in sheets) styleSheetBackground(s)
        insetsChanged()
    }

    // Tabs.

    fun createTabs(id: Long, context: Context) {
        tabs[id] = Tabs(context, id)
    }

    fun addTab(id: Long, w: HostWindow, title: String, icon: ByteArray) {
        val t = tabs[id] ?: return
        stacks[w.id]?.let { old ->
            if (old.tabs == null) {
                root.removeView(old)
                arrange()
            }
            stacks.remove(w.id)
        }
        val stack = Stack(w.context)
        stack.tabs = t
        val p = page(w, title.ifEmpty { null }, false)
        stack.pages.add(p)
        stack.addView(p.view, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        stacks[w.id] = stack
        t.stacks.add(stack)
        t.content.addView(stack, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        val bmp = if (icon.isNotEmpty()) BitmapFactory.decodeByteArray(icon, 0, icon.size) else null
        t.addItem(title, bmp)
    }

    fun showTabs(id: Long) {
        val t = tabs[id] ?: return
        t.select(0)
        front(t)
    }

    private fun applyTabBadge(bar: BottomNavigationView, i: Int, badge: String) {
        if (badge.isEmpty()) {
            bar.removeBadge(i)
            return
        }
        val b = bar.getOrCreateBadge(i)
        val n = badge.toIntOrNull()
        if (n == null) {
            b.text = badge
        } else {
            b.clearText() // shown before the number
            b.number = n
        }
    }

    fun setBadge(id: Long, i: Int, badge: String) {
        val t = tabs[id] ?: return
        t.setBadge(i, badge)
    }

    /**
     * setTabTitle changes what tab i's item reads, and the toolbar the tab's
     * stack shows while its window is at the root.
     */
    fun setTabTitle(id: Long, i: Int, title: String) {
        val t = tabs[id] ?: return
        t.setItemTitle(i, title)
        val s = t.stacks.getOrNull(i) ?: return
        val p = s.pages.firstOrNull() ?: return
        if (p.window.id in routed) return // the router's page has the toolbar's title
        val tb = p.toolbar
        if (title.isEmpty()) {
            if (tb != null) {
                p.view.removeView(tb)
                p.toolbar = null
                insetsChanged()
            }
            return
        }
        if (tb != null) {
            tb.title = title
            return
        }
        val nt = toolbar(p.window, title)
        p.view.addView(nt, 0, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT))
        p.toolbar = nt
        insetsChanged()
    }

    fun closeTabs(id: Long) {
        val t = tabs.remove(id) ?: return
        root.removeView(t)
        arrange()
    }

    /**
     * The bars around a window take the color its content fills it with:
     * its toolbar, and the bar of tabs while it is in front of its tab.
     */
    fun backgroundChanged(w: HostWindow) {
        sheetByWindow[w.id]?.let { styleSheetBackground(it) }
        val s = stacks[w.id] ?: return
        s.pages.firstOrNull { it.window === w }?.toolbar?.setBackgroundColor(w.fill)
        val t = s.tabs ?: return
        if (t.stacks.getOrNull(t.selected) === s && s.pages.lastOrNull()?.window === w) tint(w)
    }

    private fun tint(w: HostWindow) {
        if (w.fill == 0) return
        val s = stacks[w.id] ?: return
        s.tabs?.bar?.setBackgroundColor(w.fill)
    }

    private val barItems = HashMap<Long, SetBarItemsCall>() // by window, for toolbars made again

    /** Buttons at the end of the window's toolbar. */
    fun setBarItems(w: HostWindow, c: SetBarItemsCall) {
        barItems[w.id] = c
        val t = stacks[w.id]?.pages?.firstOrNull { it.window === w }?.toolbar ?: return
        t.menu.clear()
        c.titles.forEachIndexed { i, title ->
            val item = t.menu.add(0, i, i, title)
            val icon = android.util.Base64.decode(c.icons[i], android.util.Base64.DEFAULT)
            if (icon.isNotEmpty()) {
                BitmapFactory.decodeByteArray(icon, 0, icon.size)?.let { item.icon = BitmapDrawable(w.context.resources, it) }
            }
            item.setShowAsAction(android.view.MenuItem.SHOW_AS_ACTION_IF_ROOM)
        }
        t.setOnMenuItemClickListener {
            Go.send(Event.barItemClicked(c.id, it.itemId.toLong()))
            true
        }
    }

    fun setTitle(w: HostWindow, title: String) {
        if (w.id in routed) return // the router's page has the toolbar's title
        stacks[w.id]?.pages?.firstOrNull { it.window === w }?.toolbar?.title = title
    }

    /**
     * The toolbars at the top of the screen take the status bar's room, the
     * tab bars at the bottom take the navigation bar's room (never the soft
     * keyboard's), and both clear what covers the screen's sides: the
     * navigation bar of three buttons in landscape, a cutout.
     */
    fun insetsChanged() {
        val b = HostImpl.bars
        for (s in stacks.values.toSet()) {
            val inset = if (s in sheetByStack) Insets.NONE else b
            for (p in s.pages) p.toolbar?.inset(inset)
        }
        for (t in tabs.values) t.insetBar(b)
        for (w in HostImpl.windows.values) w.insetsChanged()
    }

    // Native sheets (Material BottomSheetDialog).

    class Sheet(
        val window: HostWindow,
        val stack: Stack,
        val detents: DoubleArray,
        val noGrabber: Boolean,
        val noDismiss: Boolean,
        val cornerRadius: Double,
    ) {
        var dialog: SheetDialog? = null
        var bars: Insets = Insets.NONE
        var ime: Insets = Insets.NONE
        var stateToIndex: Map<Int, Int> = emptyMap()
        var indexToState: IntArray = IntArray(0)
        val maxDetent: Double = detents.maxOrNull() ?: 1.0
        var currentIndex: Int = 0
        var dismissed = false

        fun atLargest(): Boolean = (detents.getOrNull(currentIndex) ?: maxDetent) >= maxDetent - 0.005
    }

    /**
     * A Material BottomSheetDialog that coordinates vertical scrolling inside
     * native UI (SurfaceWindow) and WebView with BottomSheetBehavior before
     * CoordinatorLayout intercepts touch events.
     */
    class SheetDialog(context: Context, val sheet: Sheet) : BottomSheetDialog(context) {
        private var downX = 0f
        private var downY = 0f
        private var decided = false
        private val loc = IntArray(2)

        override fun dispatchTouchEvent(ev: MotionEvent): Boolean {
            when (ev.actionMasked) {
                MotionEvent.ACTION_DOWN -> {
                    behavior.isDraggable = true
                    downX = ev.rawX
                    downY = ev.rawY
                    decided = false
                }
                MotionEvent.ACTION_MOVE -> {
                    if (!decided) {
                        val dx = ev.rawX - downX
                        val dy = ev.rawY - downY
                        val slop = ViewConfiguration.get(context).scaledTouchSlop * 0.75f
                        if (kotlin.math.hypot(dx.toDouble(), dy.toDouble()) >= slop) {
                            decided = true
                            val w = sheet.stack.pages.lastOrNull()?.window
                            if (w != null && w.view.isShown) {
                                w.view.getLocationOnScreen(loc)
                                val inView = downX >= loc[0] && downX <= loc[0] + w.view.width &&
                                    downY >= loc[1] && downY <= loc[1] + w.view.height
                                if (inView) {
                                    when {
                                        kotlin.math.abs(dx) > kotlin.math.abs(dy) -> behavior.isDraggable = false
                                        w is SurfaceWindow -> {
                                            if (dy >= 0 || sheet.atLargest()) {
                                                val d = HostImpl.density.toDouble()
                                                val lx = (downX - loc[0]) / d
                                                val ly = (downY - loc[1]) / d
                                                val r = Go.ask(Event.scrollsAt(w.id, lx, ly, dy / d))
                                                if (r != null && ScrollsAtReply(r).taken) {
                                                    behavior.isDraggable = false
                                                }
                                            }
                                        }
                                        w is WebWindow -> {
                                            if ((dy > 0 && w.web.canScrollVertically(-1)) ||
                                                (dy < 0 && sheet.atLargest() && w.web.canScrollVertically(1))
                                            ) {
                                                behavior.isDraggable = false
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
                MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                    val res = super.dispatchTouchEvent(ev)
                    behavior.isDraggable = true
                    return res
                }
            }
            return super.dispatchTouchEvent(ev)
        }
    }

    /** The top window of the topmost presented sheet, or null when no sheet is open. */
    fun topSheetWindow(): HostWindow? = sheets.lastOrNull()?.stack?.pages?.lastOrNull()?.window

    private fun sheetOf(w: HostWindow): Sheet? = sheetByWindow[w.id] ?: stacks[w.id]?.let { sheetByStack[it] }

    /** Insets covering a window presented inside a BottomSheetDialog. */
    fun sheetCovered(w: HostWindow): IntArray? {
        val s = sheetOf(w) ?: return null
        val decor = s.dialog?.window?.decorView ?: return IntArray(5)
        if (decor.width == 0 || decor.height == 0) return IntArray(5)
        // Walk layout positions up to the dialog's decor view: BottomSheetBehavior
        // offsets design_bottom_sheet via top, while Navigation.push animates
        // translationX (which getLocationInWindow would wrongly count as right inset).
        var x = 0
        var y = 0
        var v: View? = w.view
        while (v != null && v !== decor) {
            x += v.left
            y += v.top
            v = v.parent as? View
        }
        val vw = if (w.view.width > 0) w.view.width else decor.width
        val vh = if (w.view.height > 0) w.view.height else decor.height
        val top = maxOf(0, s.bars.top - y)
        val left = maxOf(0, s.bars.left - x)
        val bottom = maxOf(0, (y + vh) - (decor.height - s.bars.bottom))
        val right = maxOf(0, (x + vw) - (decor.width - s.bars.right))
        val ime = maxOf(0, (y + vh) - (decor.height - s.ime.bottom))
        return intArrayOf(top, left, bottom, right, ime)
    }

    fun presentSheet(w: HostWindow, detents: DoubleArray, noGrabber: Boolean, noDismiss: Boolean, cornerRadius: Double) {
        // Detach w from any previous non-sheet stack if needed.
        stacks[w.id]?.let { old ->
            if (old.tabs == null && old !in sheetByStack) {
                root.removeView(old)
                arrange()
            }
            stacks.remove(w.id)
        }
        val list = if (detents.isEmpty()) doubleArrayOf(1.0) else detents
        val stack = Stack(w.context)
        val p = page(w, null, false)
        stack.pages.add(p)
        stack.addView(p.view, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        stacks[w.id] = stack

        val s = Sheet(w, stack, list, noGrabber, noDismiss, cornerRadius)
        sheets.add(s)
        sheetByWindow[w.id] = s
        sheetByStack[stack] = s
        HostImpl.activity?.let { openSheetDialog(s, it) }
    }

    private fun openSheetDialog(s: Sheet, activity: Activity) {
        val mctx = material(activity)
        val dialog = SheetDialog(mctx, s)
        s.dialog = dialog
        dialog.setCancelable(!s.noDismiss)
        dialog.setCanceledOnTouchOutside(!s.noDismiss)
        dialog.dismissWithAnimation = true
        dialog.window?.let { WindowCompat.setDecorFitsSystemWindows(it, false) }

        val rootH = if (root.height > 0) root.height else activity.resources.displayMetrics.heightPixels
        val avail = (rootH - HostImpl.bars.top).coerceAtLeast(1)

        // Material's BottomSheetBehavior supports up to 3 resting states:
        // STATE_COLLAPSED, STATE_HALF_EXPANDED, and STATE_EXPANDED.
        val sorted = s.detents.withIndex().sortedBy { it.value }
        val picked = when {
            sorted.size <= 3 -> sorted
            else -> listOf(sorted.first(), sorted[sorted.size / 2], sorted.last())
        }

        val behavior = dialog.behavior
        behavior.isHideable = !s.noDismiss
        val containerHeight: Int
        val stateToIndex = HashMap<Int, Int>()
        val indexToState = IntArray(s.detents.size)

        when (picked.size) {
            1 -> {
                containerHeight = (avail * picked[0].value).toInt().coerceAtLeast(1)
                behavior.isFitToContents = true
                behavior.skipCollapsed = true
                stateToIndex[BottomSheetBehavior.STATE_EXPANDED] = picked[0].index
                indexToState.fill(BottomSheetBehavior.STATE_EXPANDED)
            }
            2 -> {
                containerHeight = (avail * picked[1].value).toInt().coerceAtLeast(1)
                behavior.isFitToContents = true
                behavior.skipCollapsed = false
                behavior.peekHeight = (avail * picked[0].value).toInt().coerceAtLeast(1)
                stateToIndex[BottomSheetBehavior.STATE_COLLAPSED] = picked[0].index
                stateToIndex[BottomSheetBehavior.STATE_EXPANDED] = picked[1].index
                for (i in s.detents.indices) {
                    val v = s.detents[i]
                    indexToState[i] = if (kotlin.math.abs(v - picked[0].value) <= kotlin.math.abs(v - picked[1].value)) {
                        BottomSheetBehavior.STATE_COLLAPSED
                    } else {
                        BottomSheetBehavior.STATE_EXPANDED
                    }
                }
            }
            else -> {
                containerHeight = ViewGroup.LayoutParams.MATCH_PARENT
                behavior.isFitToContents = false
                behavior.skipCollapsed = false
                behavior.expandedOffset = (avail * (1.0 - picked[2].value)).toInt().coerceAtLeast(0)
                behavior.halfExpandedRatio = picked[1].value.toFloat().coerceIn(0.01f, 0.99f)
                behavior.peekHeight = (avail * picked[0].value).toInt().coerceAtLeast(1)
                stateToIndex[BottomSheetBehavior.STATE_COLLAPSED] = picked[0].index
                stateToIndex[BottomSheetBehavior.STATE_HALF_EXPANDED] = picked[1].index
                stateToIndex[BottomSheetBehavior.STATE_EXPANDED] = picked[2].index
                for (i in s.detents.indices) {
                    val v = s.detents[i]
                    val d0 = kotlin.math.abs(v - picked[0].value)
                    val d1 = kotlin.math.abs(v - picked[1].value)
                    val d2 = kotlin.math.abs(v - picked[2].value)
                    indexToState[i] = when {
                        d0 <= d1 && d0 <= d2 -> BottomSheetBehavior.STATE_COLLAPSED
                        d1 <= d2 -> BottomSheetBehavior.STATE_HALF_EXPANDED
                        else -> BottomSheetBehavior.STATE_EXPANDED
                    }
                }
            }
        }
        s.stateToIndex = stateToIndex
        s.indexToState = indexToState

        (s.stack.parent as? ViewGroup)?.removeView(s.stack)
        val container = LinearLayout(mctx).apply { orientation = LinearLayout.VERTICAL }
        if (!s.noGrabber) {
            val handle = BottomSheetDragHandleView(mctx)
            val lp = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ).apply { gravity = Gravity.CENTER_HORIZONTAL }
            container.addView(handle, lp)
        }
        container.addView(s.stack, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))
        dialog.setContentView(container, ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, containerHeight))

        dialog.findViewById<FrameLayout>(com.google.android.material.R.id.design_bottom_sheet)?.let { sheetView ->
            sheetView.layoutParams = sheetView.layoutParams.apply { height = containerHeight }
            // What covers a page depends on where the sheet stands, which its
            // parent settles after it laid the pages out.
            (sheetView.parent as View).addOnLayoutChangeListener { _, _, _, _, _, _, _, _, _ ->
                for (p in s.stack.pages) p.window.reportSize()
            }
            if (s.noGrabber && Build.VERSION.SDK_INT >= 33) {
                sheetView.outlineProvider = ViewOutlineProvider.BACKGROUND
                sheetView.clipToOutline = true
            }
        }
        styleSheetBackground(s)

        dialog.window?.decorView?.let { decor ->
            ViewCompat.setOnApplyWindowInsetsListener(decor) { _, insets ->
                s.bars = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout())
                s.ime = insets.getInsets(WindowInsetsCompat.Type.ime())
                for (p in s.stack.pages) p.window.reportSize()
                insets
            }
        }

        behavior.addBottomSheetCallback(object : BottomSheetBehavior.BottomSheetCallback() {
            override fun onStateChanged(bottomSheet: View, newState: Int) {
                for (p in s.stack.pages) p.window.reportSize()
                val idx = s.stateToIndex[newState] ?: return
                if (idx != s.currentIndex) {
                    s.currentIndex = idx
                    Go.send(Event.sheetDetent(s.window.id, idx.toLong()))
                }
            }
            override fun onSlide(bottomSheet: View, slideOffset: Float) {}
        })

        dialog.onBackPressedDispatcher.addCallback(dialog, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (s.stack.pages.size > 1) {
                    pop(s.stack.pages.last().window, true)
                    return
                }
                val top = s.stack.pages.lastOrNull()?.window
                if (top != null) {
                    val r = Go.ask(Event.backPressed(top.id))
                    if (r != null && BackPressedReply(r).handled) return
                }
                if (!s.noDismiss) dialog.dismiss()
            }
        })

        dialog.setOnShowListener {
            behavior.state = s.indexToState.getOrElse(s.currentIndex) { BottomSheetBehavior.STATE_EXPANDED }
            container.post { for (p in s.stack.pages) p.window.reportSize() }
        }

        // Told after the dialog is gone: one closed with its Activity is no longer the sheet's by then.
        dialog.setOnDismissListener { if (s.dialog === dialog) finishSheet(s, notify = true) }

        dialog.show()
    }

    private fun styleSheetBackground(s: Sheet) {
        val sheetView = s.dialog?.findViewById<FrameLayout>(com.google.android.material.R.id.design_bottom_sheet) ?: return
        val existing = sheetView.background as? MaterialShapeDrawable
        val bg = existing ?: MaterialShapeDrawable()
        if (s.cornerRadius > 0) {
            val px = (s.cornerRadius * HostImpl.density).toFloat()
            bg.shapeAppearanceModel = ShapeAppearanceModel.builder()
                .setTopLeftCorner(CornerFamily.ROUNDED, px)
                .setTopRightCorner(CornerFamily.ROUNDED, px)
                .build()
        }
        val fill = s.window.fill
        if (fill != 0) bg.fillColor = ColorStateList.valueOf(fill)
        if (existing == null) sheetView.background = bg
    }

    private fun finishSheet(s: Sheet, notify: Boolean) {
        if (s.dismissed) return
        s.dismissed = true
        s.dialog = null
        sheets.remove(s)
        sheetByWindow.remove(s.window.id)
        sheetByStack.remove(s.stack)
        val pushed = s.stack.pages.drop(1).map { it.window.id }
        for (p in s.stack.pages) stacks.remove(p.window.id)
        for (id in pushed) Go.send(Event.popped(id))
        if (notify) Go.send(Event.sheetDismissed(s.window.id))
        HostImpl.updateBack()
    }

    private fun closeSheetQuietly(s: Sheet) {
        val d = s.dialog
        finishSheet(s, notify = false)
        d?.dismiss()
    }

    fun dismissSheet(w: HostWindow, animated: Boolean) {
        val s = sheetByWindow[w.id] ?: run {
            Go.send(Event.sheetDismissed(w.id))
            return
        }
        val d = s.dialog
        if (d == null) {
            finishSheet(s, notify = true)
            return
        }
        d.dismissWithAnimation = animated
        d.dismiss()
    }

    fun setSheetDetent(w: HostWindow, index: Int) {
        val s = sheetByWindow[w.id] ?: return
        val state = s.indexToState.getOrNull(index) ?: return
        s.currentIndex = index
        s.dialog?.behavior?.state = state
    }

    /** Temporarily closes sheet dialogs as the Activity goes away, to avoid WindowLeaked. */
    fun detachActivity() {
        for (s in sheets) {
            s.dialog?.dismiss()
            s.dialog = null
        }
    }

    /** Re-opens any live sheets on a newly created Activity. */
    fun attachActivity(a: Activity) {
        for (s in sheets.toList()) {
            if (!s.dismissed && s.dialog == null) openSheetDialog(s, a)
        }
    }
}

/**
 * Window inset types that [Navigation.Tabs.bar] pads itself for: system bars
 * and display cutouts, excluding the soft keyboard (IME) so the bar stays
 * pinned at the bottom behind the keyboard.
 */
internal val TAB_BAR_INSET_TYPES: Int =
    WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout()

/**
 * Computes relative padding (start, top, end, bottom) for [Navigation.Tabs.bar]
 * from its initial padding and the system-bar/cutout insets.
 */
internal fun tabBarPadding(
    baseStart: Int,
    baseTop: Int,
    baseEnd: Int,
    baseBottom: Int,
    insetLeft: Int,
    insetRight: Int,
    insetBottom: Int,
    rtl: Boolean,
): IntArray {
    val start = baseStart + if (rtl) insetRight else insetLeft
    val end = baseEnd + if (rtl) insetLeft else insetRight
    return intArrayOf(start, baseTop, end, baseBottom + insetBottom)
}

/**
 * Computes how many pixels of a page's bottom are covered by its Tabs'
 * overlaid BottomNavigationView: 0 if the bar has not been measured yet,
 * pageIndex is out of range, or the page (or any page below it in its stack)
 * hides the bar.
 */
internal fun tabBarOverlap(barHeight: Int, pageHidesTabs: BooleanArray, pageIndex: Int): Int {
    if (barHeight <= 0 || pageIndex !in pageHidesTabs.indices) return 0
    for (i in 0..pageIndex) {
        if (pageHidesTabs[i]) return 0
    }
    return barHeight
}

internal class TabBarItem<Icon>(var title: String, val icon: Icon?)

/**
 * Holds a [Navigation.Tabs] bar's items, badges, selection, and last measured
 * height so [Navigation.Tabs.rebuildBar] can recreate [BottomNavigationView]
 * under a new DayNight theme without losing tab state or bottom-inset height
 * before the rebuilt bar finishes layout.
 */
internal class TabBarState<Icon> {
    val items = ArrayList<TabBarItem<Icon>>()
    val badges = LinkedHashMap<Int, String>()
    var selected = 0
    var lastHeight = 0

    fun add(title: String, icon: Icon?): Int {
        val index = items.size
        items.add(TabBarItem(title, icon))
        return index
    }

    fun setTitle(index: Int, title: String) {
        items.getOrNull(index)?.title = title
    }

    fun setBadge(index: Int, badge: String) {
        if (badge.isEmpty()) badges.remove(index) else badges[index] = badge
    }

    fun rememberHeight(height: Int) {
        if (height > 0) lastHeight = height
    }

    fun effectiveHeight(measuredHeight: Int): Int =
        if (measuredHeight > 0) measuredHeight else lastHeight

    /**
     * Replays items, badges, and selection onto a freshly created bar in order
     * (items before badges and selection) so Material creates item views before
     * attaching badges or marking the active tab.
     */
    fun populate(
        addItem: (index: Int, title: String, icon: Icon?) -> Unit,
        applyBadge: (index: Int, badge: String) -> Unit,
        selectItem: (index: Int) -> Unit,
    ) {
        for ((i, item) in items.withIndex()) {
            addItem(i, item.title, item.icon)
        }
        for ((i, badge) in badges) {
            applyBadge(i, badge)
        }
        if (selected in items.indices) {
            selectItem(selected)
        }
    }
}

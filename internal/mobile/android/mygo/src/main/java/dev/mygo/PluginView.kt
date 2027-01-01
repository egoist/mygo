// The views of plugins and native modules that native UI shows: the size
// they take by themselves, and the drags that scroll the content around them.

package dev.mygo

import android.annotation.SuppressLint
import android.content.Context
import android.os.Handler
import android.os.Looper
import android.view.MotionEvent
import android.view.View
import android.view.View.MeasureSpec
import android.view.ViewConfiguration
import android.view.ViewGroup
import kotlin.math.abs

/**
 * A window showing a plugin's view, or a native module's, which a surface
 * holds. A native module's is sized: it may have a size of its own, which it
 * takes measured with no bounds, along each axis where that is any.
 */
internal class PluginViewWindow(context: Context, id: Long, private val content: View, private val sized: Boolean) : HostWindow(context, id) {
    private val pane = Pane(context)
    override val view: View get() = pane

    /** The size the view takes by itself, in pixels, 0 along an axis it has none. */
    private var own = Size(0, 0)
    /** The last width heightAt was asked, in pixels, and its answer. */
    private var cut = Size(0, 0)
    private val main = Handler(Looper.getMainLooper())
    private var checking = false
    /** The view asked for layout since it was measured, as its own size may have changed. */
    private var stale = false
    private var laying = false

    /** The size the view takes by itself, in DIPs. */
    val width get() = own.width / HostImpl.density.toDouble()
    val height get() = own.height / HostImpl.density.toDouble()

    init {
        (content.parent as? ViewGroup)?.removeView(content)
        laying = true
        pane.addView(content, content.layoutParams ?: ViewGroup.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        laying = false
        measure()
    }

    override fun setBackground(argb: Int) = content.setBackgroundColor(argb)

    private fun measure() {
        if (!sized) return
        val lp = content.layoutParams
        fun spec(asked: Int) = if (asked > 0) MeasureSpec.makeMeasureSpec(asked, MeasureSpec.EXACTLY) else MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED)
        laying = true
        content.measure(spec(lp.width), spec(lp.height))
        laying = false
        stale = false
        own = Size(
            if (lp.width == ViewGroup.LayoutParams.MATCH_PARENT) 0 else content.measuredWidth,
            if (lp.height == ViewGroup.LayoutParams.MATCH_PARENT) 0 else content.measuredHeight,
        )
        pane.restore()
    }

    /** The height in DIPs the view takes w DIPs wide, less than by itself. */
    fun heightAt(w: Double): Double {
        if (content.parent !== pane || own.height <= 0) return height
        val px = pixelsWithin(w, HostImpl.density.toDouble())
        if (px <= 0) return height
        laying = true
        content.measure(MeasureSpec.makeMeasureSpec(px, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED))
        laying = false
        cut = Size(px, content.measuredHeight)
        pane.restore()
        return cut.height / HostImpl.density.toDouble()
    }

    /**
     * Tells Go when the size the view takes by itself changed, or its height
     * at the width asked last, once what runs now has set all it sets.
     */
    fun check() {
        if (!sized || !stale || checking) return
        checking = true
        main.post {
            checking = false
            if (content.parent !== pane || holder == null) return@post
            val was = own to cut
            measure()
            if (cut.width > 0) heightAt(cut.width / HostImpl.density.toDouble())
            if (was != own to cut) Go.send(Event.viewResized(id, width, height))
        }
    }

    /** Lays the view out in the window, and has the content scroll by the drags it leaves. */
    private inner class Pane(context: Context) : ViewGroup(context) {
        private val slop = ViewConfiguration.get(context).scaledTouchSlop.toFloat()
        private val drag = ScrollDrag(slop, ViewConfiguration.getLongPressTimeout().toLong())
        private var down: MotionEvent? = null
        /** The finger is the content's. */
        private var handed = false

        init {
            // What the view draws out of its box shows, as a ripple or a shadow.
            clipChildren = false
            clipToPadding = false
        }

        override fun onMeasure(w: Int, h: Int) {
            setMeasuredDimension(MeasureSpec.getSize(w), MeasureSpec.getSize(h))
            lay(MeasureSpec.getSize(w), MeasureSpec.getSize(h))
        }

        private fun lay(w: Int, h: Int) {
            val fw = fitted(w, own.width)
            val fh = fitted(h, if (abs(w - cut.width) <= 1) cut.height else own.height)
            content.measure(MeasureSpec.makeMeasureSpec(fw, MeasureSpec.EXACTLY), MeasureSpec.makeMeasureSpec(fh, MeasureSpec.EXACTLY))
        }

        override fun onLayout(changed: Boolean, l: Int, t: Int, r: Int, b: Int) {
            if (content.parent === this) content.layout(0, 0, content.measuredWidth, content.measuredHeight)
        }

        /** Lays the view out again as it was, after measuring it otherwise. */
        fun restore() {
            if (content.parent !== this || !content.isLaidOut || width == 0 || height == 0) return
            laying = true
            lay(width, height)
            content.layout(0, 0, content.measuredWidth, content.measuredHeight)
            laying = false
        }

        override fun setLayoutParams(params: LayoutParams) {
            laying = true
            super.setLayoutParams(params)
            laying = false
        }

        // The view asks for layout as its own size may have changed.
        override fun requestLayout() {
            super.requestLayout()
            if (laying || childCount == 0) return // as the constructor asks
            stale = true
            check()
        }

        // To the view, the content that scrolls around it is a container that
        // scrolls: a button waits before it shows a press, and a slider for
        // the drag to go sideways.
        override fun shouldDelayChildPressedState() = drag.possible
        override fun canScrollVertically(direction: Int) = drag.possible

        override fun onInterceptTouchEvent(e: MotionEvent): Boolean {
            when (e.actionMasked) {
                MotionEvent.ACTION_DOWN -> {
                    down?.recycle()
                    down = MotionEvent.obtain(e)
                    handed = false
                    drag.down(e.x, e.y, e.eventTime, !pans(content, e.x - content.left, e.y - content.top) && holder?.scrollsAt(e, this) == true)
                }
                MotionEvent.ACTION_POINTER_DOWN -> drag.leave()
                MotionEvent.ACTION_MOVE -> if (drag.takes(e.x, e.y, e.eventTime)) {
                    // The content gets the finger from where it went down.
                    down?.let { holder?.forwardTouch(it, this) }
                    holder?.forwardTouch(e, this)
                    handed = true
                    return true // which cancels the touch for the view
                }
                MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> end()
            }
            return false
        }

        // What the view leaves is the content's, as a label takes no finger.
        @SuppressLint("ClickableViewAccessibility")
        override fun onTouchEvent(e: MotionEvent): Boolean {
            if (e.actionMasked == MotionEvent.ACTION_DOWN) handed = true
            if (!handed) return false
            holder?.forwardTouch(e, this)
            if (e.actionMasked == MotionEvent.ACTION_UP || e.actionMasked == MotionEvent.ACTION_CANCEL) end()
            return true
        }

        private fun end() {
            drag.leave()
            handed = false
            down?.recycle()
            down = null
        }
    }
}

internal data class Size(val width: Int, val height: Int)

/** The whole pixels within dips, which rounding may have made a little less than they were. */
internal fun pixelsWithin(dips: Double, density: Double): Int = (dips * density + 0.01).toInt()

/**
 * The size to lay a view out at along an axis, given pixels of it: its own
 * where that is a rounding away, for text not to wrap for want of a pixel.
 */
internal fun fitted(given: Int, own: Int): Int = if (own > 0 && abs(given - own) <= 1) own else given

/**
 * A finger on a view the content scrolls around: the view's while it taps,
 * drags sideways or rested first, and the content's once it drags up or down.
 */
internal class ScrollDrag(private val slop: Float, private val rest: Long) {
    /** Whether the content may still take the finger. */
    var possible = false
        private set
    private var x = 0f
    private var y = 0f
    private var at = 0L

    fun down(x: Float, y: Float, time: Long, scrolls: Boolean) {
        this.x = x
        this.y = y
        at = time
        possible = scrolls
    }

    fun leave() { possible = false }

    /** Whether the content takes the finger, now at x, y. */
    fun takes(x: Float, y: Float, time: Long): Boolean {
        if (!possible) return false
        val dx = abs(x - this.x)
        val dy = abs(y - this.y)
        if (dx <= slop && dy <= slop) {
            if (time - at > rest) possible = false
            return false
        }
        possible = false
        return dy > dx && time - at <= rest
    }
}

/** Whether v, or a view in it at x, y of it, scrolls up or down itself, and keeps its drags. */
private fun pans(v: View, x: Float, y: Float): Boolean {
    if (v.canScrollVertically(1) || v.canScrollVertically(-1)) return true
    if (v !is ViewGroup) return false
    for (i in v.childCount - 1 downTo 0) {
        val c = v.getChildAt(i)
        val cx = x + v.scrollX - c.left - c.translationX
        val cy = y + v.scrollY - c.top - c.translationY
        if (c.visibility == View.VISIBLE && cx >= 0 && cy >= 0 && cx < c.width && cy < c.height && pans(c, cx, cy)) return true
    }
    return false
}

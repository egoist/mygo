package dev.mygo

import android.content.Context
import android.graphics.Rect
import android.os.Bundle
import android.text.InputType
import android.hardware.display.DisplayManager
import android.view.Choreographer
import android.view.InputDevice
import android.view.ActionMode
import android.view.KeyEvent
import android.widget.Magnifier
import android.view.Menu
import android.view.MenuItem
import android.view.MotionEvent
import android.view.PointerIcon
import android.view.SurfaceHolder
import android.view.SurfaceView
import android.view.View
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityManager
import android.view.accessibility.AccessibilityNodeInfo
import android.view.accessibility.AccessibilityNodeProvider
import androidx.core.view.accessibility.AccessibilityNodeInfoCompat
import android.view.inputmethod.BaseInputConnection
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputMethodManager
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.roundToInt
import kotlin.math.roundToLong
import kotlin.math.sin

private fun stylusTilt(e: MotionEvent, pointer: Int, history: Int = -1): Pair<Long, Long> {
    val tilt = if (history < 0) e.getAxisValue(MotionEvent.AXIS_TILT, pointer)
        else e.getHistoricalAxisValue(MotionEvent.AXIS_TILT, pointer, history)
    val orientation = if (history < 0) e.getAxisValue(MotionEvent.AXIS_ORIENTATION, pointer)
        else e.getHistoricalAxisValue(MotionEvent.AXIS_ORIENTATION, pointer, history)
    // Android's tilt is the angle off the screen's normal, and orientation
    // where the tip points, clockwise from up: the pen leans the other way,
    // which is what Pointer Events' angles tell, as Chromium converts them.
    val lean = sin(tilt)
    val x = atan2(-sin(orientation) * lean, cos(tilt))
    val y = atan2(cos(orientation) * lean, cos(tilt))
    return Math.toDegrees(x.toDouble()).roundToLong() to Math.toDegrees(y.toDouble()).roundToLong()
}

/**
 * A window showing native UI, which Go draws with OpenGL ES into the
 * surface's ANativeWindow. The view gives Go the display's refreshes
 * (Choreographer), the fingers, a hardware keyboard, the soft keyboard
 * (an InputConnection, with the composing text of input methods) and
 * TalkBack's questions.
 *
 * The frames go to a SurfaceView, the cheapest to show, until the content
 * shows views of the platform. That one reaches the screen apart from the
 * window the views are in, which would trail what is drawn around them: while
 * any shows, the frames go to a Picture, which the window draws among them.
 */
class SurfaceWindow(context: Context, id: Long) : HostWindow(context, id) {
    /** The window's number, which views' own id would shadow. */
    private val wid: Long = id
    /** What takes the fingers, the keys and the focus. It draws nothing itself. */
    private val surface = Surface(context)
    /** Shows the frames while no view does. */
    private val screen = Screen(context)
    /** Shows the frames in the window, while views show and a while after. */
    private var picture: Picture? = null
    /** The surface, and the views it holds under what it shows and above it. */
    private val box: android.widget.FrameLayout = object : android.widget.FrameLayout(context) {
        init { isChildrenDrawingOrderEnabled = true }

        // The views in the order the content paints them, and the frame
        // between those under it and those above it: none of them moves in
        // the box for it, which would end what a finger does on it.
        override fun getChildDrawingOrder(count: Int, i: Int): Int {
            val o = order?.takeIf { it.size == count } ?: drawingOrder().also { order = it }
            return o.getOrElse(i) { i }
        }

        private fun drawingOrder(): IntArray {
            val (over, under) = held.partition { it.above }
            return (listOf(screen) + under.map { it.clip } + listOfNotNull(picture) + surface + over.map { it.clip })
                .map { indexOfChild(it) }.filter { it >= 0 }.toIntArray()
        }

        // Under a view that shows nothing yet, as a video before its first
        // frame, is the content's color, not the surface's last frame.
        override fun drawChild(canvas: android.graphics.Canvas, child: View, time: Long): Boolean {
            val more = super.drawChild(canvas, child, time)
            if (child === screen && picture?.visibility == View.VISIBLE) background?.draw(canvas)
            return more
        }

        override fun onAttachedToWindow() {
            super.onAttachedToWindow()
            // Before the surface's own, which places it.
            viewTreeObserver.addOnPreDrawListener(preDraw)
        }

        override fun onDetachedFromWindow() {
            viewTreeObserver.removeOnPreDrawListener(preDraw)
            super.onDetachedFromWindow()
        }
    }.apply {
        for (v in listOf(screen, surface)) addView(v, android.widget.FrameLayout.LayoutParams(android.widget.FrameLayout.LayoutParams.MATCH_PARENT, android.widget.FrameLayout.LayoutParams.MATCH_PARENT))
    }
    /** The box's children in the order it draws them, null once that changed. */
    private var order: IntArray? = null

    private fun reorder() {
        order = null
        box.invalidate()
    }

    private val preDraw = android.view.ViewTreeObserver.OnPreDrawListener {
        // Android 10 (and at times 11) shows a surface again as the app comes
        // back to the front, whatever the views around it, so a window a view
        // hides (its tab is not the one selected, a page was pushed over it,
        // another stack is in front) would show over the one that is: while
        // hidden, the surface stands far off the screen, where it goes then.
        // Its frames stay, ready for when it shows.
        if (android.os.Build.VERSION.SDK_INT < 31) {
            val x = if (box.isShown) 0f else 100_000f
            if (screen.translationX != x) screen.translationX = x
        }
        drawsPicture()
    }
    override val view: View get() = box
    /** The ANativeWindow Go was told of, the screen's or the picture's, 0 for none. */
    private var native = 0L
    /** The screen's ANativeWindow while it has a surface. */
    private var screenNative = 0L
    private var framePending = false
    private val frame = Choreographer.FrameCallback { frameTimeNanos ->
        framePending = false
        val at = frameTimeNanos / 1e9
        // Waited for, a frame in the window shows in the draw that follows
        // this callback, with the views where it put them.
        if (inPicture) askFrame(at) else Go.send(Event.frame(wid, at))
    }

    /** Whether Go draws into the picture. */
    private val inPicture get() = native != 0L && native == picture?.native

    private fun askFrame(at: Double) {
        Go.ask(Event.frameWithViews(wid, at))
        picture?.latch()
    }

    /** Whether Go presented a frame on the surface since it was made or resized (FirstFrame). */
    private var drawnOnSurface = false
    /**
     * What the SurfaceView waits for to show the window's draw with the
     * surface, as surfaceRedrawNeededAsync gave them: Go's first frame on it.
     */
    private val redraws = ArrayList<Runnable>()
    private val main = android.os.Handler(android.os.Looper.getMainLooper())
    private val redrawTimeout = Runnable { finishRedraws() }
    /** The display's refresh rate Go was last told, 0 for none yet. */
    private var hz = 0.0
    private var displayListening = false
    private val displayListener = object : DisplayManager.DisplayListener {
        override fun onDisplayAdded(displayId: Int) {}
        override fun onDisplayRemoved(displayId: Int) {}
        // The refresh rate changes as the display switches modes, as the
        // rate preferFastest asks for takes effect.
        override fun onDisplayChanged(displayId: Int) {
            if (native != 0L && displayId == surface.display?.displayId) tellSurface(false)
        }
    }

    /**
     * Go presented its first frame on the surface (FirstFrame): the window's
     * draw that waits for it shows, with the frame.
     */
    fun drawn() {
        drawnOnSurface = true
        finishRedraws()
        if (inPicture) {
            val first = picture?.visibility != View.VISIBLE
            picture?.visibility = View.VISIBLE
            picture?.latch()
            places?.let(::placeNow)
            places = null
            // Once the window has shown the picture over it.
            if (first) afterFrames { if (inPicture && !leaving) screen.visibility = View.INVISIBLE }
        } else if (leaving) {
            // Once the surface shows, under the picture.
            afterFrames { if (leaving && native == screenNative && drawnOnSurface) left() }
        }
    }

    /** Runs f once what the window draws now has had the time to show. */
    private fun afterFrames(f: () -> Unit) {
        Choreographer.getInstance().postFrameCallback { Choreographer.getInstance().postFrameCallback { f() } }
    }

    /**
     * Has Go's frames go into the window, for views to show among them, and
     * returns the ANativeWindow they go to. The views, and the picture, show
     * with Go's first frame on it, over the surface's last.
     */
    fun drawInWindow(): Long {
        leaving = false
        main.removeCallbacks(leave)
        if (!surface.isAttachedToWindow || surface.width == 0 || surface.height == 0) return 0
        val p = picture ?: Picture(context).also {
            picture = it
            it.visibility = View.INVISIBLE
            box.addView(it, 1, android.widget.FrameLayout.LayoutParams(android.widget.FrameLayout.LayoutParams.MATCH_PARENT, android.widget.FrameLayout.LayoutParams.MATCH_PARENT))
            reorder()
        }
        if (!p.open(surface.width, surface.height)) return 0
        if (native != p.native) {
            native = p.native
            drawnOnSurface = false
            drawBy = 0L
        }
        // What Go is told next may be of the surface before, as its size.
        tellSurface(true)
        return native
    }

    /** Where the content put its views, until Go's first frame on the picture. */
    private var places: ByteArray? = null
    /** The frames are on their way back to the SurfaceView. */
    private var leaving = false
    private val leave = Runnable {
        if (picture != null && held.none { it.visible }) {
            leaving = true
            screen.visibility = View.VISIBLE // whose surface, once made, Go is told of
        }
    }

    /** The frames go to the SurfaceView again: the picture goes. */
    private fun left() {
        leaving = false
        main.removeCallbacks(leave)
        val p = picture ?: return
        p.suspend()
        picture = null
        box.removeView(p)
        p.release()
        reorder()
        screen.visibility = View.VISIBLE
    }

    /** Has the frames go back to the SurfaceView, unless a view shows within a while. */
    private fun leaveLater() {
        main.removeCallbacks(leave)
        if (picture != null && !leaving && held.none { it.visible }) main.postDelayed(leave, LEAVE_AFTER_MS)
    }

    /** When to stop waiting for Go's frame on a picture that shows, as uptimeMillis tells it. */
    private var drawBy = 0L

    /**
     * Whether the window may draw now. A picture that shows and was resized,
     * or whose window came back, first gets Go's frame, for the window not to
     * show the one before, stretched or gone.
     */
    private fun drawsPicture(): Boolean {
        if (!inPicture || drawnOnSurface || picture?.visibility != View.VISIBLE) return true
        askFrame(System.nanoTime() / 1e9)
        // The frame may have moved views, which are laid out first.
        if (drawnOnSurface) return !box.isLayoutRequested
        return android.os.SystemClock.uptimeMillis() > drawBy
    }

    private fun finishRedraws() {
        main.removeCallbacks(redrawTimeout)
        if (redraws.isEmpty()) return
        val done = ArrayList(redraws)
        redraws.clear()
        for (r in done) r.run()
    }

    /**
     * Tells Go the surface, and the display's refresh rate now: the active
     * mode's, not the fastest it has, which it may not switch to. Only when
     * the rate changed, unless created.
     */
    private fun tellSurface(created: Boolean) {
        val rate = surface.display?.refreshRate?.toDouble()?.takeIf { it > 0 } ?: 60.0
        if (!created && rate == hz) return
        hz = rate
        listenToDisplay(true)
        if (created) {
            toldWidth = surface.width
            toldHeight = surface.height
        }
        Go.send(Event.surfaceChanged(wid, native, toldWidth / density, toldHeight / density, density, rate))
    }

    /** The surface's size in pixels, as Go was last told of it. */
    private var toldWidth = 0
    private var toldHeight = 0

    /**
     * The surface's buffers changed size, as the screen rotated: Go makes
     * its EGL surface anew on them, as GLSurfaceView and Flutter do. The
     * driver takes the buffers' size and rotation (the transform hint) as
     * an EGL surface is made, and an old one draws the next frame at the
     * old size or rotation, which the system drops: an idle window shows a
     * black screen or the frame before the rotation until something drew
     * again (#2219). The window's draw waits for that frame
     * (surfaceRedrawNeededAsync), as it does for the first.
     */
    private fun tellResized(w: Int, h: Int) {
        if (native == 0L || (w == toldWidth && h == toldHeight)) return
        toldWidth = w
        toldHeight = h
        drawnOnSurface = false
        Go.send(Event.surfaceChanged(wid, native, w / density, h / density, density, hz))
    }

    private fun listenToDisplay(on: Boolean) {
        if (on == displayListening) return
        displayListening = on
        val dm = context.getSystemService(Context.DISPLAY_SERVICE) as DisplayManager
        if (on) dm.registerDisplayListener(displayListener, main) else dm.unregisterDisplayListener(displayListener)
    }

    // The input being edited, as Go last told it (SetTextInput): the text
    // around the selection, from base, and offsets in UTF-16 units of the
    // document, as InputConnection counts.
    private var input = SetTextInputCall(markStart = -1, markEnd = -1)
    private val editing get() = input.active

    private var nodes: List<Node>? = null
    /** Whether the content takes the system's back. */
    var backAvailable = false

    // Behind the surface, whose frames a color of its own would hide.
    override fun setBackground(argb: Int) {
        box.setBackgroundColor(argb)
    }

    /** What clips a view the surface holds, which gets only the fingers that are the view's. */
    private inner class Clip(context: Context) : android.widget.FrameLayout(context) {
        override fun dispatchTouchEvent(e: MotionEvent): Boolean {
            // Above the surface the finger comes here first.
            val h = held.firstOrNull { it.clip === this }
            if (h?.above == true && e.actionMasked == MotionEvent.ACTION_DOWN) {
                val x = left + e.x
                val y = top + e.y
                if (!h.takes(x.toInt(), y.toInt())) return false
                Go.send(Event.viewPressed(wid, x / density, y / density))
            }
            return super.dispatchTouchEvent(e)
        }
    }

    /** A view the surface holds, in a view that clips it. */
    private class Held(val window: HostWindow, val clip: android.widget.FrameLayout) {
        var box = Rect()
        /** It shows above the frames, rather than through their holes. */
        var above = false
        var covers = emptyList<Rect>()
            set(v) {
                field = v
                // The window's own over all of it, as a dialog or what disables
                // it: TalkBack would press it all the same.
                clip.importantForAccessibility = if (v.any { it.contains(box) }) View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
                    else View.IMPORTANT_FOR_ACCESSIBILITY_AUTO
            }
        private var shown: Boolean? = null
        val visible get() = shown == true
        private var radii = FloatArray(4)

        /**
         * Cuts the view's corners to radii, in its pixels, from the top-left
         * clockwise: each its own from Android 11, which clips to a path,
         * and before it only where they are the same.
         */
        fun round(radii: FloatArray) {
            if (radii.contentEquals(this.radii)) return
            this.radii = radii
            val same = radii.all { it == radii[0] }
            val cut = radii.any { it > 0f } && (same || android.os.Build.VERSION.SDK_INT >= 30)
            window.view.clipToOutline = cut
            window.view.outlineProvider = if (!cut) android.view.ViewOutlineProvider.BACKGROUND else object : android.view.ViewOutlineProvider() {
                override fun getOutline(v: View, o: android.graphics.Outline) {
                    if (same) {
                        o.setRoundRect(0, 0, v.width, v.height, radii[0])
                        return
                    }
                    val p = android.graphics.Path()
                    val each = FloatArray(8) { radii[it / 2] }
                    p.addRoundRect(0f, 0f, v.width.toFloat(), v.height.toFloat(), each, android.graphics.Path.Direction.CW)
                    if (android.os.Build.VERSION.SDK_INT >= 30) o.setPath(p)
                }
            }
        }

        fun takes(x: Int, y: Int): Boolean {
            if (clip.visibility != View.VISIBLE || !box.contains(x, y) || covers.any { it.contains(x, y) }) return false
            val v = window.view
            return insideCorners((x + 0.5f - box.left - v.left) / v.scaleX, (y + 0.5f - box.top - v.top) / v.scaleY, v.width.toFloat(), v.height.toFloat())
        }

        /** Whether x, y of the view, w by h, is inside its corners (platform.InsideCorners). */
        private fun insideCorners(x: Float, y: Float, w: Float, h: Float): Boolean {
            for (i in 0..3) {
                val r = radii[i]
                if (r <= 0f) continue
                val dx = if (i == 0 || i == 3) r - x else x - (w - r)
                val dy = if (i < 2) r - y else y - (h - r)
                if (dx > 0f && dy > 0f && dx * dx + dy * dy > r * r) return false
            }
            return true
        }

        /**
         * Shows the view or hides it, and pauses a web view while it is
         * hidden, unless its page asked not to be throttled. Hiding the clip
         * is not enough for one: its own visibility stays VISIBLE, the only
         * one Chromium reads, so its page would stay visible and go on
         * drawing frames, on the renderer thread the web views of an app
         * share.
         */
        fun show(on: Boolean) {
            if (shown == on) return
            shown = on
            clip.visibility = if (on) View.VISIBLE else View.GONE
            if (on) (window as? PluginViewWindow)?.check()
            val w = window as? WebWindow ?: return
            if (!w.throttles) return
            w.paused = !on
        }
    }

    /** The views it holds, those shown in the order the content paints them. */
    private val held = ArrayList<Held>()

    /** Holds a view, under what the surface shows or above it. */
    fun hold(w: HostWindow) {
        w.holder = this
        (w.view.parent as? android.view.ViewGroup)?.removeView(w.view)
        val clip = Clip(context)
        // A view above shows what it draws out of its box, cut by the clip.
        clip.clipChildren = false
        clip.addView(w.view, android.widget.FrameLayout.LayoutParams(0, 0, android.view.Gravity.TOP or android.view.Gravity.LEFT))
        held.add(Held(w, clip).apply { show(false) })
        box.addView(clip, android.widget.FrameLayout.LayoutParams(0, 0, android.view.Gravity.TOP or android.view.Gravity.LEFT))
        reorder()
    }

    fun release(w: HostWindow) {
        val i = held.indexOfFirst { it.window === w }
        if (i < 0) return
        box.removeView(held[i].clip)
        held.removeAt(i)
        reorder()
        leaveLater()
    }

    fun placeViews(places: ByteArray) {
        // Those of a frame drawn while the surface was about to come back.
        if (leaving && places.isNotEmpty()) drawInWindow()
        if (inPicture && !drawnOnSurface) this.places = places else placeNow(places)
    }

    private fun placeNow(places: ByteArray) {
        val r = WireReader(places)
        val d = density
        fun rect(): Rect {
            val x = r.float()
            val y = r.float()
            val w = r.float()
            val h = r.float()
            return Rect((x * d).roundToInt(), (y * d).roundToInt(), ((x + w) * d).roundToInt(), ((y + h) * d).roundToInt())
        }
        val shown = ArrayList<Held>()
        var turned = false
        while (!r.done()) {
            val id = r.int()
            val frame = rect()
            val clip = rect()
            val w = (r.float() * d).roundToInt()
            val h0 = (r.float() * d).roundToInt()
            val radii = FloatArray(4) { (r.float() * d).toFloat() }
            val opacity = r.float().toFloat()
            val above = r.bool()
            val covers = List(r.int().toInt()) { rect() }
            val h = held.firstOrNull { it.window.id == id } ?: continue
            lay(h.clip, clip.left, clip.top, clip.width(), clip.height())
            // Laid out at the size the content gives it, and scaled as a
            // picture of it where a transform around it scales it; on whole
            // pixels, as the frame is, unless it is scaled.
            val scaled = w > 0 && h0 > 0 && (kotlin.math.abs(w - frame.width()) > 1 || kotlin.math.abs(h0 - frame.height()) > 1)
            if (lay(h.window.view, frame.left - clip.left, frame.top - clip.top, if (scaled) w else frame.width(), if (scaled) h0 else frame.height())) {
                h.window.view.post { h.window.reportSize() }
            }
            h.window.view.pivotX = 0f
            h.window.view.pivotY = 0f
            h.window.view.scaleX = if (scaled) frame.width().toFloat() / w else 1f
            h.window.view.scaleY = if (scaled) frame.height().toFloat() / h0 else 1f
            h.round(radii)
            h.clip.alpha = opacity
            // Above, the clip goes past the view's own box, which alone takes
            // the finger.
            turned = turned || h.above != above
            h.above = above
            h.box = if (above) Rect(clip).apply { if (!intersect(frame)) setEmpty() } else clip
            h.covers = covers
            h.show(true)
            shown.add(h)
        }
        val rest = held.filter { it !in shown }
        for (h in rest) h.show(false)
        val all = rest + shown
        if (turned || all != held) {
            held.clear()
            held.addAll(all)
            reorder()
        }
        if (shown.isEmpty()) leaveLater() else main.removeCallbacks(leave)
    }

    /**
     * Puts v at x, y of what it is in, w by h, and reports whether that resized
     * it. One that only moves, as in each frame of a scroll, is not laid out.
     */
    private fun lay(v: View, x: Int, y: Int, w: Int, h: Int): Boolean {
        val lp = v.layoutParams as android.widget.FrameLayout.LayoutParams
        val dx = x - lp.leftMargin
        val dy = y - lp.topMargin
        lp.leftMargin = x
        lp.topMargin = y
        if (lp.width == w && lp.height == h) {
            if (dx != 0) v.offsetLeftAndRight(dx)
            if (dy != 0) v.offsetTopAndBottom(dy)
            return false
        }
        lp.width = w
        lp.height = h
        v.layoutParams = lp
        return true
    }

    /** Whether the content scrolls by a finger at e of from, a view it holds, dragging up or down. */
    fun scrollsAt(e: MotionEvent, from: View): Boolean {
        val p = onSurface(e, from)
        val r = Go.ask(Event.scrollsAt(wid, p.x / density, p.y / density, -1.0))
        p.recycle()
        return r != null && ScrollsAtReply(r).taken
    }

    /** A finger going down on a view it holds, which gets it: the content hears of it. */
    private fun heldTakes(e: MotionEvent): Boolean {
        val x = e.x.toInt()
        val y = e.y.toInt()
        if (held.none { !it.above && it.takes(x, y) }) return false
        if (e.actionMasked == MotionEvent.ACTION_DOWN) Go.send(Event.viewPressed(wid, e.x / density, e.y / density))
        return true
    }

    /** A copy of e, an event of the view from, in the surface's coordinates. */
    private fun onSurface(e: MotionEvent, from: View): MotionEvent {
        val a = IntArray(2)
        val b = IntArray(2)
        from.getLocationInWindow(a)
        surface.getLocationInWindow(b)
        val copy = MotionEvent.obtain(e)
        if (from.scaleX != 1f || from.scaleY != 1f) copy.transform(android.graphics.Matrix().apply { setScale(from.scaleX, from.scaleY) })
        copy.offsetLocation((a[0] - b[0]).toFloat(), (a[1] - b[1]).toFloat())
        return copy
    }

    /** Gives the content a finger on a view it holds that scrolls it. */
    fun forwardTouch(e: MotionEvent, from: View) {
        val copy = onSurface(e, from)
        surface.onTouchEvent(copy)
        copy.recycle()
    }

    /** Forwards a pointer wheel scroll event from a ScrollToContainer child view. */
    fun forwardScroll(e: MotionEvent, from: View): Boolean {
        val copy = onSurface(e, from)
        val handled = surface.onGenericMotionEvent(copy)
        copy.recycle()
        return handled
    }

    fun requestFrame() {
        if (framePending) return
        framePending = true
        Choreographer.getInstance().postFrameCallback(frame)
    }

    override fun close() {
        if (framePending) Choreographer.getInstance().removeFrameCallback(frame)
        imeFocus.close()
        main.removeCallbacks(leave)
        finishRedraws()
        picture?.suspend()
        releaseScreen()
        listenToDisplay(false)
        asksFastest(false)
    }

    /** Lets go of an ANativeWindow, which Go draws into no more. */
    private fun releaseNative(window: Long) {
        if (window == 0L) return
        if (window == native) {
            Go.ask(Event.surfaceDestroyed(wid))
            native = 0
            listenToDisplay(false)
        }
        MyGoNative.releaseNativeWindow(window)
    }

    private fun releaseScreen() {
        val w = screenNative
        screenNative = 0
        releaseNative(w)
    }

    private val density get() = HostImpl.density.toDouble()
    /** The virtual view that stands for the input in focus, to autofill. */
    private val autofillNode = 1

    private val imeFocus = ImeFocus(
        isFocused = { surface.isFocused },
        hasWindowFocus = { surface.hasWindowFocus() },
        isAttached = { surface.isAttachedToWindow },
        isImeActive = {
            val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            imm.isActive(surface)
        },
        requestFocus = { surface.requestFocus() },
        restartInput = {
            val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            imm.restartInput(surface)
        },
        showSoftInput = {
            val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            imm.showSoftInput(surface, 0)
        },
        hideSoftInput = {
            val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            imm.hideSoftInputFromWindow(surface.windowToken, 0)
        },
        post = { surface.post(it) },
        removeCallbacks = { surface.removeCallbacks(it) },
    )

    fun setTextInput(c: SetTextInputCall) {
        val was = input
        input = c
        tellAutofill(was, c)
        val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
        val traits = was.multiline != c.multiline || was.secure != c.secure || was.keyboard != c.keyboard || was.returnKey != c.returnKey ||
            was.capitalize != c.capitalize || was.autocorrect != c.autocorrect || was.autofill != c.autofill
        when {
            c.active && (!was.active || traits || c.serial != was.serial) -> {
                imeFocus.show(restart = true)
            }
            !c.active -> {
                imeFocus.hide(wasActive = was.active)
            }
            c.active -> {
                if (c.show != was.show) imeFocus.show(restart = false)
                if (c.selStart != was.selStart || c.selEnd != was.selEnd || c.markStart != was.markStart || c.markEnd != was.markEnd) {
                    imm.updateSelection(surface, c.selStart.toInt(), c.selEnd.toInt(), c.markStart.toInt(), c.markEnd.toInt())
                }
            }
        }
    }

    /** Sends an edit and takes the state after it, which the keyboard goes on to read at once. */
    private fun edit(msg: ByteArray) {
        val r = Go.ask(msg) ?: return
        val st = TextStateReply(r)
        val c = input
        val changed = st.selStart != c.selStart || st.selEnd != c.selEnd || st.markStart != c.markStart || st.markEnd != c.markEnd
        c.text = st.text
        c.base = st.base
        c.length = st.length
        c.selStart = st.selStart
        c.selEnd = st.selEnd
        c.markStart = st.markStart
        c.markEnd = st.markEnd
        if (autofillHint(c) != null) {
            context.getSystemService(android.view.autofill.AutofillManager::class.java)
                ?.notifyValueChanged(surface, autofillNode, android.view.autofill.AutofillValue.forText(wholeText(c)))
        }
        if (changed) {
            val imm = context.getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
            imm.updateSelection(surface, c.selStart.toInt(), c.selEnd.toInt(), c.markStart.toInt(), c.markEnd.toInt())
        }
    }

    /** The part of the document from a to b, the host's copy holding it or not. */
    private fun document(a: Int, b: Int): CharSequence {
        val c = input
        val lo = a - c.base.toInt()
        val hi = b - c.base.toInt()
        if (lo >= 0 && hi <= c.text.length && lo <= hi) return c.text.substring(lo, hi)
        val r = Go.ask(Event.textRange(wid, a.toLong(), b.toLong())) ?: return ""
        return TextRangeReply(r).text
    }

    /** A mouse's pointer, on a Chromebook or a tablet with one. */
    fun setCursor(cursor: String) {
        val kind = when (cursor) {
            "text" -> PointerIcon.TYPE_TEXT
            "pointer" -> PointerIcon.TYPE_HAND
            "move" -> PointerIcon.TYPE_ALL_SCROLL
            "resizeX" -> PointerIcon.TYPE_HORIZONTAL_DOUBLE_ARROW
            "resizeY" -> PointerIcon.TYPE_VERTICAL_DOUBLE_ARROW
            "grab" -> PointerIcon.TYPE_GRAB
            "grabbing" -> PointerIcon.TYPE_GRABBING
            "crosshair" -> PointerIcon.TYPE_CROSSHAIR
            "notAllowed" -> PointerIcon.TYPE_NO_DROP
            "none" -> PointerIcon.TYPE_NULL
            else -> PointerIcon.TYPE_DEFAULT
        }
        surface.pointerIcon = PointerIcon.getSystemIcon(context, kind)
    }

    private var actionMode: ActionMode? = null

    /** The system's floating menu of the editing commands asked for. */
    fun showMenu(c: ShowMenuCall) {
        actionMode?.finish()
        val d = density
        val at = Rect((c.x * d).toInt(), (c.y * d).toInt(), (c.x * d).toInt() + 1, (c.y * d).toInt() + 1)
        actionMode = surface.startActionMode(object : ActionMode.Callback2() {
            override fun onCreateActionMode(m: ActionMode, menu: Menu): Boolean {
                val labels = mapOf("cut" to android.R.string.cut, "copy" to android.R.string.copy,
                    "paste" to android.R.string.paste, "selectAll" to android.R.string.selectAll)
                c.actions.forEachIndexed { i, name -> labels[name]?.let { menu.add(0, i, i, it) } }
                return true
            }
            override fun onPrepareActionMode(m: ActionMode, menu: Menu) = false
            override fun onActionItemClicked(m: ActionMode, item: MenuItem): Boolean {
                c.actions.getOrNull(item.itemId)?.let { edit(Event.textCommand(wid, it)) }
                m.finish()
                return true
            }
            override fun onDestroyActionMode(m: ActionMode) { actionMode = null }
            override fun onGetContentRect(m: ActionMode, v: View, out: Rect) { out.set(at) }
        }, ActionMode.TYPE_FLOATING)
    }

    /** Finishes the menu of showMenu, as what it was for went. */
    fun hideMenu() { actionMode?.finish() }

    private var magnifier: Magnifier? = null // API 28
    private var magnified: View? = null

    /** The system's magnifier of what is at a point. */
    fun showMagnifier(c: ShowMagnifierCall) {
        if (android.os.Build.VERSION.SDK_INT < 28) return
        // Of the surface it magnifies, or of the window.
        val of = if (inPicture) surface else screen
        val m = magnifier?.takeIf { magnified === of } ?: newMagnifier(of).also {
            magnifier?.dismiss()
            magnifier = it
            magnified = of
        }
        m.show((c.x * density).toFloat(), (c.y * density).toFloat())
    }

    /** A magnifier of the surface: its builder is API 29, Android 9 has the constructor. */
    @androidx.annotation.RequiresApi(28)
    @Suppress("DEPRECATION")
    private fun newMagnifier(of: View): Magnifier =
        if (android.os.Build.VERSION.SDK_INT >= 29) Magnifier.Builder(of).build() else Magnifier(of)

    fun hideMagnifier() {
        if (android.os.Build.VERSION.SDK_INT >= 28) magnifier?.dismiss()
    }

    fun accessibilityChanged(focus: Long) {
        val next = if (focus > 0L) focus.toInt() else View.NO_ID
        val focusChanged = next != inputFocus
        inputFocus = next
        nodes = null
        sendContentChanged()
        if (focusChanged && inputFocus != View.NO_ID) {
            sendVirtual(inputFocus, AccessibilityEvent.TYPE_VIEW_FOCUSED)
        }
    }

    private fun tree(): List<Node> {
        nodes?.let { return it }
        val r = Go.ask(Event.accessibilityTree(wid)) ?: return emptyList()
        val n = Node.decode(AccessibilityTreeReply(r).nodes)
        nodes = n
        if (accessFocus != View.NO_ID && n.none { it.id.toInt() == accessFocus }) accessFocus = View.NO_ID
        if (hoveredNode != View.NO_ID && n.none { it.id.toInt() == hoveredNode }) hoveredNode = View.NO_ID
        return n
    }

    /** The display's fastest refresh, null before Android 11, which takes no asking. */
    private fun fastest(): Float? =
        if (android.os.Build.VERSION.SDK_INT < 30) null else surface.display?.supportedModes?.maxOfOrNull { it.refreshRate }

    /** Whether this window is one of those asking the activity's for the fastest refresh. */
    private var asking = false

    /**
     * Asks the display for its fastest refresh, for frames in the window: no
     * surface of theirs can, as the SurfaceView's does (preferFastest).
     */
    private fun asksFastest(on: Boolean) {
        if (on == asking) return
        asking = on
        fastAsked += if (on) 1 else -1
        val w = Native.activity?.window ?: return
        val hz = if (fastAsked > 0) fastest() ?: 0f else 0f
        if (w.attributes.preferredRefreshRate != hz) w.attributes = w.attributes.apply { preferredRefreshRate = hz }
    }

    /**
     * Shows Go's frames as a part of what the window draws. The texture takes
     * the last of the frames Go presented and holds none back, and the GPU,
     * not a thread, waits for one to be drawn.
     */
    private inner class Picture(context: Context) : android.view.TextureView(context), android.view.TextureView.SurfaceTextureListener {
        private var texture: android.graphics.SurfaceTexture? = null
        private var out: android.view.Surface? = null
        /** The ANativeWindow of the texture, 0 while the window is out of sight. */
        var native = 0L
            private set

        init {
            isOpaque = false // the holes the views show through
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
            surfaceTextureListener = this
        }

        /** Makes what Go draws into, w by h, and reports whether there is one. */
        fun open(w: Int, h: Int): Boolean {
            val t = texture ?: android.graphics.SurfaceTexture(false).also {
                texture = it
                out = android.view.Surface(it)
                setSurfaceTexture(it)
            }
            t.setDefaultBufferSize(w, h)
            if (native == 0L) native = MyGoNative.nativeWindow(out!!)
            asksFastest(native != 0L)
            return native != 0L
        }

        /**
         * Has the window's next draw show the last frame presented. By itself
         * it does a refresh later, as the message telling of the frame waits for
         * this one to be over.
         */
        fun latch() {
            // What has the view take the frame, there being no call for it.
            super.onSizeChanged(width, height, width, height)
            invalidate()
        }

        /** Takes the ANativeWindow from Go; the last frame stays. */
        fun suspend() {
            val w = native
            native = 0
            releaseNative(w)
        }

        fun release() {
            out?.release()
            out = null
        }

        override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
            super.onSizeChanged(w, h, oldw, oldh)
            if (!inPicture || w == 0 || h == 0) return
            drawBy = android.os.SystemClock.uptimeMillis() + FIRST_FRAME_WAIT_MS
            tellResized(w, h)
            reportSize()
            requestFrame()
        }

        // The app went to the background, or a screen of a stack or a tab took
        // the place of the window's, which its SurfaceView would lose its
        // surface by; or it came back.
        override fun onWindowVisibilityChanged(visibility: Int) {
            super.onWindowVisibilityChanged(visibility)
            if (picture !== this) return
            if (visibility != View.VISIBLE) {
                suspend()
                // Nothing to wait for: the surface comes back with the window.
                if (leaving) main.post { if (leaving && this@SurfaceWindow.native == 0L) left() }
            } else if (native == 0L && !leaving && surface.width > 0 && open(surface.width, surface.height)) {
                this@SurfaceWindow.native = native
                drawnOnSurface = false
                drawBy = android.os.SystemClock.uptimeMillis() + FIRST_FRAME_WAIT_MS
                tellSurface(true)
                requestFrame()
            }
        }

        override fun onSurfaceTextureAvailable(t: android.graphics.SurfaceTexture, w: Int, h: Int) {}
        override fun onSurfaceTextureSizeChanged(t: android.graphics.SurfaceTexture, w: Int, h: Int) {}
        override fun onSurfaceTextureUpdated(t: android.graphics.SurfaceTexture) {}
        override fun onSurfaceTextureDestroyed(t: android.graphics.SurfaceTexture): Boolean {
            suspend()
            release()
            texture = null
            return true
        }
    }

    /** Shows Go's frames as a surface of their own, under the window. */
    private inner class Screen(context: Context) : SurfaceView(context), SurfaceHolder.Callback2 {
        init {
            holder.addCallback(this)
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
        }

        override fun surfaceCreated(h: SurfaceHolder) {
            // The view takes keys from the start: without the focus, a TV
            // remote's first arrow only moves the focus to it. A web view
            // in focus as the surface comes back keeps it.
            if (rootView.findFocus() == null) surface.requestFocus()
            screenNative = MyGoNative.nativeWindow(h.surface)
            if (picture != null && !leaving) return
            native = screenNative
            drawnOnSurface = false
            tellSurface(true)
        }

        override fun surfaceRedrawNeeded(h: SurfaceHolder) {}

        /**
         * The window shows its draw with the surface once drawingFinished
         * runs: for a surface just made or resized, after Go's first frame
         * on it (drawn), rather than with the surface empty, black, or with
         * the frame before the rotation, for a frame or more, as
         * GLSurfaceView waits for its frame. Android's splash stays
         * meanwhile, or the rotation's animation. A surface Go drew on
         * already is done at once, as by default; and should Go draw
         * nothing, the window shows after a while all the same.
         */
        override fun surfaceRedrawNeededAsync(h: SurfaceHolder, drawingFinished: Runnable) {
            if (drawnOnSurface || native == 0L || native != screenNative) {
                drawingFinished.run()
                return
            }
            if (redraws.isEmpty()) main.postDelayed(redrawTimeout, FIRST_FRAME_WAIT_MS)
            redraws.add(drawingFinished)
            requestFrame()
        }

        override fun surfaceChanged(h: SurfaceHolder, format: Int, w: Int, ht: Int) {
            preferFastest(h)
            if (native != screenNative) return
            tellResized(w, ht)
            reportSize()
            requestFrame()
        }

        /**
         * Asks the display for its fastest refresh, which Choreographer then
         * gives. From Android 12, the two-argument form switches only where
         * the switch is seamless, which a switch from 60 Hz to 120 Hz often
         * is not: the app asks for it always.
         */
        private fun preferFastest(h: SurfaceHolder) {
            if (android.os.Build.VERSION.SDK_INT < 30) return
            val hz = fastest() ?: return
            val s = h.surface
            runCatching {
                if (android.os.Build.VERSION.SDK_INT >= 31) {
                    s.setFrameRate(hz, android.view.Surface.FRAME_RATE_COMPATIBILITY_DEFAULT, android.view.Surface.CHANGE_FRAME_RATE_ALWAYS)
                } else {
                    s.setFrameRate(hz, android.view.Surface.FRAME_RATE_COMPATIBILITY_DEFAULT)
                }
            }
        }

        override fun surfaceDestroyed(h: SurfaceHolder) {
            // Nothing is left to wait for on this surface.
            finishRedraws()
            releaseScreen()
        }
    }

    private inner class Surface(context: Context) : View(context) {
        init {
            setWillNotDraw(true) // nor counts as covering the surface
            isFocusable = true
            isFocusableInTouchMode = true
            // Native UI rings what has the focus itself: Android's own
            // highlight would gray the whole window, which has the focus
            // from the start, wherever a remote or a keyboard is used.
            defaultFocusHighlightEnabled = false
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_YES
        }

        override fun onAttachedToWindow() {
            super.onAttachedToWindow()
            imeFocus.onAttachedToWindow()
        }

        override fun onWindowFocusChanged(hasWindowFocus: Boolean) {
            super.onWindowFocusChanged(hasWindowFocus)
            imeFocus.onWindowFocusChanged(hasWindowFocus)
        }

        // Touch exploration hovers virtual nodes, as ExploreByTouchHelper does;
        // a mouse or stylus hovers Go's pointer.
        override fun dispatchHoverEvent(e: MotionEvent): Boolean {
            if (exploreByTouch(e)) return true
            return super.dispatchHoverEvent(e)
        }

        // A mouse's pointer hovers.
        override fun onHoverEvent(e: MotionEvent): Boolean {
            if (e.getToolType(0) == MotionEvent.TOOL_TYPE_FINGER) return false
            val d = density
            val phase = if (e.actionMasked == MotionEvent.ACTION_HOVER_EXIT) "cancel" else "move"
            val kind = when (e.getToolType(0)) {
                MotionEvent.TOOL_TYPE_STYLUS -> "pen"
                else -> "mouse"
            }
            val (tiltX, tiltY) = if (kind == "pen") stylusTilt(e, 0) else 0L to 0L
            val pressure = if (kind == "pen") e.getPressure(0).toDouble() else 0.0
            Go.send(Event.touch(wid, 0, phase, kind, e.x / d, e.y / d, pressure, 0, e.eventTime / 1000.0, tiltX, tiltY, 0, mods(e.metaState)))
            return true
        }

        // A finger on a view it holds passes through to it, under this view.
        override fun dispatchTouchEvent(e: MotionEvent): Boolean {
            if (e.actionMasked == MotionEvent.ACTION_DOWN && heldTakes(e)) return false
            return super.dispatchTouchEvent(e)
        }

        override fun onTouchEvent(e: MotionEvent): Boolean {
            val d = density
            fun kind(i: Int) = when (e.getToolType(i)) {
                MotionEvent.TOOL_TYPE_MOUSE -> "mouse"
                MotionEvent.TOOL_TYPE_STYLUS -> "pen"
                else -> "touch"
            }
            fun send(i: Int, phase: String, history: Int = -1) {
                val (tiltX, tiltY) = if (kind(i) == "pen") stylusTilt(e, i, history) else 0L to 0L
                val past = history >= 0
                val x = if (past) e.getHistoricalX(i, history) else e.getX(i)
                val y = if (past) e.getHistoricalY(i, history) else e.getY(i)
                val pressure = if (past) e.getHistoricalPressure(i, history) else e.getPressure(i)
                val time = if (past) e.getHistoricalEventTime(history) else e.eventTime
                Go.send(Event.touch(wid, e.getPointerId(i).toLong(), phase, kind(i), x / d, y / d,
                    pressure.toDouble(), e.buttonState.toLong().coerceAtLeast(1), time / 1000.0, tiltX, tiltY, 0, mods(e.metaState)))
            }
            // The moves the system batched into this one since the last
            // frame, each at its own time, as VelocityTracker takes them:
            // on a fast screen most of the finger's way.
            fun sendHistory() {
                for (h in 0 until e.historySize) for (i in 0 until e.pointerCount) {
                    send(i, "move", h)
                }
            }
            when (e.actionMasked) {
                MotionEvent.ACTION_DOWN, MotionEvent.ACTION_POINTER_DOWN -> send(e.actionIndex, "down")
                MotionEvent.ACTION_MOVE -> {
                    sendHistory()
                    for (i in 0 until e.pointerCount) send(i, "move")
                }
                MotionEvent.ACTION_UP, MotionEvent.ACTION_POINTER_UP -> send(e.actionIndex, "up")
                MotionEvent.ACTION_CANCEL -> for (i in 0 until e.pointerCount) send(i, "cancel")
            }
            return true
        }

        override fun onGenericMotionEvent(e: MotionEvent): Boolean {
            if (e.isFromSource(InputDevice.SOURCE_CLASS_POINTER) && e.actionMasked == MotionEvent.ACTION_SCROLL) {
                val d = density
                val line = 48.0
                Go.send(Event.scroll(wid, e.x / d, e.y / d, -e.getAxisValue(MotionEvent.AXIS_HSCROLL) * line,
                    -e.getAxisValue(MotionEvent.AXIS_VSCROLL) * line, false, "", mods(e.metaState)))
                return true
            }
            return super.onGenericMotionEvent(e)
        }

        /** The modifier keys held, as Go's platform.Modifiers. */
        private fun mods(meta: Int): Long =
            (if (meta and KeyEvent.META_SHIFT_ON != 0) 1L else 0L) or (if (meta and KeyEvent.META_CTRL_ON != 0) 2L else 0L) or
                (if (meta and KeyEvent.META_ALT_ON != 0) 4L else 0L) or (if (meta and KeyEvent.META_META_ON != 0) 8L else 0L)

        private fun key(code: Int, e: KeyEvent, down: Boolean): Boolean {
            val keyChar = e.getUnicodeChar(e.metaState and (KeyEvent.META_CTRL_MASK or KeyEvent.META_META_MASK).inv())
            val name = keyName(code, e.flags, keyChar, KeyEvent.isModifierKey(code)) ?: return false
            val text = if (e.unicodeChar > 0) String(Character.toChars(e.unicodeChar)) else ""
            // Keys typing text type it, which the content takes as text,
            // whatever Go answered: its text inputs take a printable key
            // as handled, as the text comes after it, as on macOS. Space
            // types too; keys with Control or Meta are shortcuts.
            val types = down && editing && text.isNotEmpty() && (keyNames[code] == null || code == KeyEvent.KEYCODE_SPACE) &&
                !e.isCtrlPressed && !e.isMetaPressed
            // The word an input method marks around the cursor, as LatinIME
            // does once the cursor moved, stays where it is, and so does the
            // cursor, as in TextView: the content commits its marked text
            // at a key with the cursor after it, so the key, typed in the
            // middle of the word, came at its end.
            if (types && input.markStart >= 0) edit(Event.textSelect(wid, input.selStart, input.selEnd))
            val r = Go.ask(Event.key(wid, down, name, text, mods(e.metaState), e.repeatCount > 0, e.scanCode.toLong())) ?: return false
            val handled = KeyReply(r).handled
            if (types) {
                edit(Event.textReplace(wid, false, 0, 0, text))
                return true
            }
            return handled
        }

        override fun onKeyDown(code: Int, e: KeyEvent) = key(code, e, true) || super.onKeyDown(code, e)
        override fun onKeyUp(code: Int, e: KeyEvent) = key(code, e, false) || super.onKeyUp(code, e)

        override fun onCheckIsTextEditor() = editing

        override fun onCreateInputConnection(info: EditorInfo): InputConnection? {
            if (!editing) return null
            val c = input
            info.inputType = inputType(c)
            info.imeOptions = EditorInfo.IME_FLAG_NO_FULLSCREEN or when (c.returnKey) {
                "go" -> EditorInfo.IME_ACTION_GO
                "next" -> EditorInfo.IME_ACTION_NEXT
                "search" -> EditorInfo.IME_ACTION_SEARCH
                "send" -> EditorInfo.IME_ACTION_SEND
                "done" -> EditorInfo.IME_ACTION_DONE
                else -> if (c.multiline) EditorInfo.IME_ACTION_NONE else EditorInfo.IME_ACTION_DONE
            }
            if (c.keyboard == "ascii") info.imeOptions = info.imeOptions or EditorInfo.IME_FLAG_FORCE_ASCII
            if (c.multiline && c.returnKey.isEmpty()) info.imeOptions = info.imeOptions or EditorInfo.IME_FLAG_NO_ENTER_ACTION
            info.initialSelStart = c.selStart.toInt()
            info.initialSelEnd = c.selEnd.toInt()
            // The text around the selection, as TextView gives it, for the
            // keyboard to know before it asks (none for a password).
            if (android.os.Build.VERSION.SDK_INT >= 30) info.setInitialSurroundingSubText(c.text, c.base.toInt())
            info.packageName = context.packageName
            return Connection(this)
        }

        override fun getAccessibilityNodeProvider(): AccessibilityNodeProvider = accessProvider

        // Autofill: to the system, the input in focus is the one field of a
        // form of its own. The window's surface draws it: only this says what
        // it is, so that saved passwords and codes from SMS reach it.
        override fun onProvideAutofillVirtualStructure(s: android.view.ViewStructure, flags: Int) {
            s.setClassName(javaClass.name)
            val c = input
            val hint = autofillHint(c)
            if (!editing || hint == null) return
            val child = s.newChild(s.addChildCount(1))
            child.setAutofillId(s.autofillId!!, autofillNode)
            child.setClassName("android.widget.EditText")
            child.setAutofillType(AUTOFILL_TYPE_TEXT)
            child.setAutofillHints(arrayOf(hint))
            child.setInputType(inputType(c))
            child.setDataIsSensitive(c.secure)
            child.setVisibility(VISIBLE)
            child.setFocused(true)
            child.setFocusable(true)
            child.setEnabled(true)
            child.setDimens((c.x * density).toInt(), (c.y * density).toInt(), 0, 0, (c.width * density).toInt(), (c.height * density).toInt())
            child.setAutofillValue(android.view.autofill.AutofillValue.forText(wholeText(c)))
        }

        override fun autofill(values: android.util.SparseArray<android.view.autofill.AutofillValue>) {
            val v = values.get(autofillNode) ?: return
            if (!editing || !v.isText) return
            edit(Event.textReplace(wid, true, 0, input.length, v.textValue.toString()))
        }
    }

    /** The hint of Android's autofill for an input's traits, null for none. */
    private fun autofillHint(c: SetTextInputCall): String? = when (c.autofill) {
        "username" -> View.AUTOFILL_HINT_USERNAME
        "password", "newPassword" -> View.AUTOFILL_HINT_PASSWORD
        "oneTimeCode" -> "smsOTPCode" // androidx.autofill's HintConstants
        "email" -> View.AUTOFILL_HINT_EMAIL_ADDRESS
        "name" -> View.AUTOFILL_HINT_NAME
        "phone" -> View.AUTOFILL_HINT_PHONE
        "address" -> View.AUTOFILL_HINT_POSTAL_ADDRESS
        "postalCode" -> View.AUTOFILL_HINT_POSTAL_CODE
        "creditCard" -> View.AUTOFILL_HINT_CREDIT_CARD_NUMBER
        else -> null
    }

    /** The input's whole text, which the host's copy may hold only part of. */
    private fun wholeText(c: SetTextInputCall): String =
        if (c.base == 0L && c.text.length.toLong() == c.length) c.text else document(0, c.length.toInt()).toString()

    /** Tells the system's autofill what the input did, for those it knows of. */
    private fun tellAutofill(was: SetTextInputCall, c: SetTextInputCall) {
        val am = context.getSystemService(android.view.autofill.AutofillManager::class.java) ?: return
        val had = was.active && autofillHint(was) != null
        val has = c.active && autofillHint(c) != null
        val another = c.serial != was.serial || !was.active
        if (had && (!c.active || another)) {
            am.notifyViewExited(surface, autofillNode)
            // A form sent or left: the system may offer to save what it holds.
            if (was.secure && was.length > 0 && !has) am.commit()
        }
        if (has && (!had || another)) {
            val at = IntArray(2)
            surface.getLocationOnScreen(at)
            val x = at[0] + (c.x * density).toInt()
            val y = at[1] + (c.y * density).toInt()
            val r = Rect(x, y, x + (c.width * density).toInt(), y + (c.height * density).toInt())
            surface.importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_YES
            am.notifyViewEntered(surface, autofillNode, r)
        }
    }

    /** The inputType of EditorInfo for an input's traits. */
    private fun inputType(c: SetTextInputCall): Int {
        var t = when (c.keyboard) {
            "number" -> InputType.TYPE_CLASS_NUMBER
            "decimal" -> InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL or InputType.TYPE_NUMBER_FLAG_SIGNED
            "phone" -> InputType.TYPE_CLASS_PHONE
            "email" -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS
            "url" -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI
            else -> InputType.TYPE_CLASS_TEXT
        }
        if (c.secure) {
            t = if (t and InputType.TYPE_MASK_CLASS == InputType.TYPE_CLASS_NUMBER) {
                InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_VARIATION_PASSWORD
            } else {
                InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
            }
            return t
        }
        if (t and InputType.TYPE_MASK_CLASS != InputType.TYPE_CLASS_TEXT) return t
        if (c.multiline) t = t or InputType.TYPE_TEXT_FLAG_MULTI_LINE
        val plain = c.keyboard.isEmpty() || c.keyboard == "search"
        t = t or when (c.capitalize) {
            "characters" -> InputType.TYPE_TEXT_FLAG_CAP_CHARACTERS
            "words" -> InputType.TYPE_TEXT_FLAG_CAP_WORDS
            "sentences" -> InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
            "none" -> 0
            else -> if (plain) InputType.TYPE_TEXT_FLAG_CAP_SENTENCES else 0
        }
        t = t or when (c.autocorrect) {
            "off" -> InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
            "on" -> InputType.TYPE_TEXT_FLAG_AUTO_CORRECT
            else -> if (plain) InputType.TYPE_TEXT_FLAG_AUTO_CORRECT else 0
        }
        return t
    }

    /** The soft keyboard's edits, to Go. */
    private inner class Connection(v: View) : BaseInputConnection(v, false) {
        override fun commitText(t: CharSequence, newCursorPosition: Int): Boolean {
            edit(Event.textReplace(wid, false, 0, 0, t.toString()))
            placeCursor(t.length, newCursorPosition)
            return true
        }

        // Gboard puts a suggestion the user taps in place with replaceText
        // (API 34). BaseInputConnection's own replaceText edits its stand-in
        // Editable, which nothing here reads: the word stayed as typed. As the
        // documentation says, it is finishComposingText, setSelection and
        // commitText in one.
        override fun replaceText(
            start: Int,
            end: Int,
            text: CharSequence,
            newCursorPosition: Int,
            textAttribute: android.view.inputmethod.TextAttribute?,
        ): Boolean {
            val a = minOf(start, end).coerceIn(0, input.length.toInt())
            val b = maxOf(start, end).coerceIn(0, input.length.toInt())
            finishComposingText()
            setSelection(a, b)
            return commitText(text, newCursorPosition)
        }

        override fun commitCompletion(c: android.view.inputmethod.CompletionInfo): Boolean {
            c.text?.let { edit(Event.textReplace(wid, false, 0, 0, it.toString())) }
            return true
        }

        // A correction the input method made is in the text already: it
        // tells of it after committing the word itself, for the editor to
        // flash it, as TextView does, with nothing to edit. Gboard tells of
        // its corrections of words typed on a hardware keyboard: edited
        // again, a word came twice and the cursor went back.
        override fun commitCorrection(c: android.view.inputmethod.CorrectionInfo) = true

        override fun setComposingText(t: CharSequence, newCursorPosition: Int): Boolean {
            // The selection in the text composed, from the cursor Android
            // places relative to it: past it, the common case, or before.
            val n = t.length.toLong()
            val at = if (newCursorPosition > 0) n else 0L
            edit(Event.textMark(wid, false, 0, 0, t.toString(), at, at))
            return true
        }

        override fun setComposingRegion(start: Int, end: Int): Boolean {
            val a = minOf(start, end).coerceAtLeast(0)
            val b = maxOf(start, end).coerceAtMost(input.length.toInt())
            // No region is no composing text, as in BaseInputConnection.
            if (a >= b) return finishComposingText()
            // Marking text leaves the selection where it is, as TextView
            // does. The content's marked text holds the selection, though,
            // and an input method may name a region the selection has left:
            // LatinIME marks the word before the cursor some time after it
            // hears of it, and keys of a hardware keyboard typed meanwhile
            // went past it. Marked, the cursor went back into the word and
            // the keys after came before the ones typed since. That region
            // stays unmarked: the input method heard where the cursor went,
            // and marks the word again from there.
            val lo = minOf(input.selStart, input.selEnd).toInt()
            val hi = maxOf(input.selStart, input.selEnd).toInt()
            if (lo < a || hi > b) return true
            val text = document(a, b).toString()
            edit(Event.textMark(wid, true, a.toLong(), b.toLong(), text, (lo - a).toLong(), (hi - a).toLong()))
            return true
        }

        override fun finishComposingText(): Boolean {
            edit(Event.textUnmark(wid))
            return true
        }

        override fun deleteSurroundingText(before: Int, after: Int): Boolean {
            edit(Event.textDelete(wid, before.toLong(), after.toLong()))
            return true
        }

        override fun deleteSurroundingTextInCodePoints(before: Int, after: Int): Boolean {
            // Units of the text around the selection.
            val a = minOf(input.selStart, input.selEnd).toInt()
            val b = maxOf(input.selStart, input.selEnd).toInt()
            val text = { from: Int, to: Int -> document(from, to).toString() }
            val units = codePointUnitsBefore(a, before, text)
            val unitsAfter = codePointUnitsAfter(b, after, input.length.toInt(), text)
            edit(Event.textDelete(wid, units.toLong(), unitsAfter.toLong()))
            return true
        }

        override fun setSelection(start: Int, end: Int): Boolean {
            edit(Event.textSelect(wid, start.toLong(), end.toLong()))
            return true
        }

        private fun placeCursor(committed: Int, newCursorPosition: Int) {
            // Past the text, as nearly all input methods ask, is where the
            // insertion leaves it.
            if (newCursorPosition == 1) return
            val end = input.selEnd.toInt()
            val at = if (newCursorPosition > 0) end + newCursorPosition - 1 else end - committed + newCursorPosition
            val p = at.coerceIn(0, input.length.toInt()).toLong()
            edit(Event.textSelect(wid, p, p))
        }

        override fun sendKeyEvent(e: KeyEvent): Boolean {
            // A shortcut, as Control+A that selects all before a delete,
            // goes the way of a hardware keyboard's keys, as
            // BaseInputConnection sends them to the view, and the
            // keyboard reads the text after it.
            if (e.isCtrlPressed || e.isMetaPressed) {
                surface.dispatchKeyEvent(e)
                if (e.action == KeyEvent.ACTION_DOWN) edit(Event.textState(wid))
                return true
            }
            if (e.action == KeyEvent.ACTION_DOWN) when (e.keyCode) {
                KeyEvent.KEYCODE_DEL -> edit(Event.textCommand(wid, "deleteBackward"))
                KeyEvent.KEYCODE_FORWARD_DEL -> edit(Event.textCommand(wid, "deleteForward"))
                KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_NUMPAD_ENTER -> edit(Event.textCommand(wid, "newline"))
                KeyEvent.KEYCODE_TAB -> edit(Event.textCommand(wid, "tab"))
                KeyEvent.KEYCODE_DPAD_LEFT -> edit(Event.textCommand(wid, "left"))
                KeyEvent.KEYCODE_DPAD_RIGHT -> edit(Event.textCommand(wid, "right"))
                KeyEvent.KEYCODE_DPAD_UP -> edit(Event.textCommand(wid, "up"))
                KeyEvent.KEYCODE_DPAD_DOWN -> edit(Event.textCommand(wid, "down"))
                else -> if (e.unicodeChar > 0) edit(Event.textReplace(wid, false, 0, 0, String(Character.toChars(e.unicodeChar))))
            }
            return true
        }

        override fun performEditorAction(action: Int): Boolean {
            edit(Event.textCommand(wid, "newline"))
            return true
        }

        override fun performContextMenuAction(action: Int): Boolean {
            when (action) {
                android.R.id.selectAll -> edit(Event.textCommand(wid, "selectAll"))
                android.R.id.cut -> edit(Event.textCommand(wid, "cut"))
                android.R.id.copy -> edit(Event.textCommand(wid, "copy"))
                android.R.id.paste -> edit(Event.textCommand(wid, "paste"))
                else -> return false
            }
            return true
        }

        override fun getTextBeforeCursor(n: Int, flags: Int): CharSequence {
            val a = minOf(input.selStart, input.selEnd).toInt()
            return document(startBefore(a, n), a)
        }

        override fun getTextAfterCursor(n: Int, flags: Int): CharSequence {
            val b = maxOf(input.selStart, input.selEnd).toInt()
            return document(b, endAfter(b, n, input.length.toInt()))
        }

        // BaseInputConnection's own reads its stand-in Editable, which it
        // knows is empty, and falls back to three questions, each a read
        // of the document. One read, with where its text starts, as
        // TextView answers.
        @androidx.annotation.RequiresApi(31)
        override fun getSurroundingText(beforeLength: Int, afterLength: Int, flags: Int): android.view.inputmethod.SurroundingText {
            val a = minOf(input.selStart, input.selEnd).toInt()
            val b = maxOf(input.selStart, input.selEnd).toInt()
            val start = startBefore(a, beforeLength)
            val text = document(start, endAfter(b, afterLength, input.length.toInt()))
            return android.view.inputmethod.SurroundingText(text, a - start, b - start, start)
        }

        override fun getSelectedText(flags: Int): CharSequence? {
            val a = minOf(input.selStart, input.selEnd).toInt()
            val b = maxOf(input.selStart, input.selEnd).toInt()
            return if (a == b) null else document(a, b)
        }

        override fun getExtractedText(req: android.view.inputmethod.ExtractedTextRequest?, flags: Int): android.view.inputmethod.ExtractedText {
            val c = input
            return android.view.inputmethod.ExtractedText().apply {
                text = c.text
                startOffset = c.base.toInt()
                // The text whole, not a change in it, as TextView reports.
                partialStartOffset = -1
                partialEndOffset = -1
                selectionStart = c.selStart.toInt() - c.base.toInt()
                selectionEnd = c.selEnd.toInt() - c.base.toInt()
            }
        }

        override fun getCursorCapsMode(reqModes: Int): Int {
            val a = minOf(input.selStart, input.selEnd).toInt()
            return android.text.TextUtils.getCapsMode(document(maxOf(0, a - 64), a).toString(), minOf(a, 64), reqModes)
        }
    }

    /** The element TalkBack's cursor is on. */
    private var accessFocus = View.NO_ID
    /** The element with Go's keyboard focus. */
    private var inputFocus = View.NO_ID
    /** The element under a finger exploring the screen by touch. */
    private var hoveredNode = View.NO_ID
    private val accessProvider = Provider()

    private fun accessibilityManager(): AccessibilityManager? =
        context.getSystemService(Context.ACCESSIBILITY_SERVICE) as? AccessibilityManager

    private fun exploreByTouch(e: MotionEvent): Boolean {
        val am = accessibilityManager() ?: return false
        if (!am.isEnabled || !am.isTouchExplorationEnabled) return false
        return when (e.actionMasked) {
            MotionEvent.ACTION_HOVER_ENTER, MotionEvent.ACTION_HOVER_MOVE -> {
                val id = Node.hitTest(tree(), e.x / density, e.y / density)
                updateHovered(id)
                id != View.NO_ID
            }
            MotionEvent.ACTION_HOVER_EXIT -> {
                if (hoveredNode != View.NO_ID) {
                    updateHovered(View.NO_ID)
                    true
                } else {
                    false
                }
            }
            else -> false
        }
    }

    private fun updateHovered(id: Int) {
        if (hoveredNode == id) return
        val prev = hoveredNode
        hoveredNode = id
        // Enter before exit, as ExploreByTouchHelper does, so TalkBack moves
        // straight to the new item without announcing a gap.
        if (id != View.NO_ID) sendVirtual(id, AccessibilityEvent.TYPE_VIEW_HOVER_ENTER)
        if (prev != View.NO_ID) sendVirtual(prev, AccessibilityEvent.TYPE_VIEW_HOVER_EXIT)
    }

    private fun newAccessibilityEvent(type: Int): AccessibilityEvent {
        // The constructor with a type is API 30, obtain what came before.
        @Suppress("DEPRECATION")
        return if (android.os.Build.VERSION.SDK_INT >= 30) AccessibilityEvent(type) else AccessibilityEvent.obtain(type)
    }

    private fun sendContentChanged() {
        notifyAccessibilityContentChanged(accessibilityManager()?.isEnabled == true) { eventType, changeTypes ->
            val e = newAccessibilityEvent(eventType)
            e.contentChangeTypes = changeTypes
            surface.sendAccessibilityEventUnchecked(e)
        }
    }

    private fun sendVirtual(id: Int, type: Int) {
        if (accessibilityManager()?.isEnabled != true) return
        val e = newAccessibilityEvent(type)
        e.packageName = context.packageName
        val n = nodes?.firstOrNull { it.id.toInt() == id }
        e.className = n?.className ?: surface.javaClass.name
        if (n != null) {
            val label = if (n.role == 9L) n.value.ifEmpty { n.label } else n.label
            if (label.isNotEmpty()) e.text.add(label)
            if (type == AccessibilityEvent.TYPE_VIEW_SCROLLED && n.setSize > 0L) {
                e.itemCount = n.setSize.toInt()
            }
        }
        e.setSource(surface, id)
        (surface.parent as? android.view.ViewGroup)?.requestSendAccessibilityEvent(surface, e)
    }

    /** TalkBack's view of the elements of native UI, as virtual views. */
    private inner class Provider : AccessibilityNodeProvider() {
        override fun createAccessibilityNodeInfo(virtualId: Int): AccessibilityNodeInfo? {
            val nodes = tree()
            val byId = HashMap<Int, Node>(nodes.size)
            for (item in nodes) byId[item.id.toInt()] = item
            if (virtualId == View.NO_ID) {
                val info = AccessibilityNodeInfo.obtain(surface)
                surface.onInitializeAccessibilityNodeInfo(info)
                for (item in nodes) {
                    val parentId = item.parent.toInt()
                    if (parentId == 0 || !byId.containsKey(parentId)) {
                        info.addChild(surface, item.id.toInt())
                    }
                }
                return info
            }
            val n = byId[virtualId] ?: return null
            val info = AccessibilityNodeInfo.obtain(surface, virtualId)
            // What Android added after the minimum SDK (state descriptions
            // in 30, tooltips and headings in 28) goes through androidx,
            // which keeps it in the node's extras before, where TalkBack
            // reads it: the setters themselves would throw NoSuchMethodError.
            val compat = AccessibilityNodeInfoCompat.wrap(info)
            val parentId = n.parent.toInt()
            val parentNode = if (parentId != 0) byId[parentId] else null
            if (parentNode != null) {
                info.setParent(surface, parentId)
            } else {
                info.setParent(surface)
            }
            val children = nodes.filter { it.parent == n.id }
            for (child in children) {
                info.addChild(surface, child.id.toInt())
            }
            val structural = n.isContainer && children.isNotEmpty()
            info.packageName = context.packageName
            info.className = n.className
            if (structural) {
                info.contentDescription = n.label.ifEmpty { null }
            } else if (n.role == 9L) {
                // A text field: its text, under its name's hint, as EditText.
                info.isEditable = true
                info.text = n.value.ifEmpty { null }
                info.hintText = n.label
                info.isShowingHintText = n.value.isEmpty()
                info.isPassword = n.states and 128 != 0L
            } else {
                info.text = n.label.ifEmpty { null }
                if (n.value.isNotEmpty()) compat.stateDescription = n.value
            }
            if (n.hint.isNotEmpty()) compat.tooltipText = n.hint
            val d = density
            val parentBox = Rect((n.x * d).toInt(), (n.y * d).toInt(), ((n.x + n.w) * d).toInt(), ((n.y + n.h) * d).toInt())
            @Suppress("DEPRECATION")
            info.setBoundsInParent(parentBox)
            val screenBox = Rect(parentBox)
            val loc = IntArray(2)
            surface.getLocationOnScreen(loc)
            screenBox.offset(loc[0], loc[1])
            info.setBoundsInScreen(screenBox)
            info.isEnabled = n.states and 2 == 0L
            info.isCheckable = n.isCheckable
            info.isChecked = n.isChecked
            info.isSelected = n.isSelected
            compat.isHeading = n.role == 43L
            info.isVisibleToUser = n.states and 1024 == 0L && !parentBox.isEmpty
            info.isScrollable = n.isScrollable
            n.collectionInfo(children)?.let { c ->
                compat.setCollectionInfo(
                    AccessibilityNodeInfoCompat.CollectionInfoCompat.obtain(
                        c.rowCount, c.columnCount, c.hierarchical, c.selectionMode,
                    ),
                )
            }
            n.collectionItemInfo(parentNode)?.let { item ->
                compat.setCollectionItemInfo(
                    AccessibilityNodeInfoCompat.CollectionItemInfoCompat.obtain(
                        item.rowIndex, item.rowSpan, item.columnIndex, item.columnSpan, item.heading, item.selected,
                    ),
                )
            }
            if (structural) {
                info.isFocusable = false
                info.isFocused = false
                compat.isScreenReaderFocusable = false
            } else {
                val focusable = n.states and 1 != 0L
                info.isFocusable = focusable
                info.isFocused = inputFocus == virtualId
                compat.isScreenReaderFocusable = true
                info.isAccessibilityFocused = accessFocus == virtualId
                info.addAction(
                    if (accessFocus == virtualId) AccessibilityNodeInfo.AccessibilityAction.ACTION_CLEAR_ACCESSIBILITY_FOCUS
                    else AccessibilityNodeInfo.AccessibilityAction.ACTION_ACCESSIBILITY_FOCUS,
                )
                if (focusable && n.actions and Node.FLAG_FOCUS != 0L && inputFocus != virtualId) {
                    info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_FOCUS)
                }
                if (n.actions and Node.FLAG_PRESS != 0L) {
                    info.isClickable = true
                    info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_CLICK)
                }
                if (n.actions and Node.FLAG_LONG_PRESS != 0L) {
                    info.isLongClickable = true
                    info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_LONG_CLICK)
                }
            }
            if (n.actions and (Node.FLAG_INCREMENT or Node.FLAG_SCROLL_DOWN or Node.FLAG_SCROLL_RIGHT) != 0L) {
                info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_FORWARD)
            }
            if (n.actions and (Node.FLAG_DECREMENT or Node.FLAG_SCROLL_UP or Node.FLAG_SCROLL_LEFT) != 0L) {
                info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_BACKWARD)
            }
            if (n.actions and Node.FLAG_SCROLL_UP != 0L) info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_UP)
            if (n.actions and Node.FLAG_SCROLL_DOWN != 0L) info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_DOWN)
            if (n.actions and Node.FLAG_SCROLL_LEFT != 0L) info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_LEFT)
            if (n.actions and Node.FLAG_SCROLL_RIGHT != 0L) info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_RIGHT)
            if (n.actions and Node.FLAG_SCROLL_INTO_VIEW != 0L) info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SHOW_ON_SCREEN)
            if (n.actions and Node.FLAG_EXPAND != 0L) {
                info.addAction(
                    if (n.states and 32 != 0L) AccessibilityNodeInfo.AccessibilityAction.ACTION_COLLAPSE
                    else AccessibilityNodeInfo.AccessibilityAction.ACTION_EXPAND,
                )
            }
            return info
        }

        override fun findFocus(focus: Int): AccessibilityNodeInfo? {
            val id = when (focus) {
                AccessibilityNodeInfo.FOCUS_ACCESSIBILITY -> accessFocus
                AccessibilityNodeInfo.FOCUS_INPUT -> inputFocus
                else -> View.NO_ID
            }
            return if (id == View.NO_ID) null else createAccessibilityNodeInfo(id)
        }

        override fun performAction(virtualId: Int, action: Int, args: Bundle?): Boolean {
            if (virtualId == View.NO_ID) {
                return surface.performAccessibilityAction(action, args)
            }
            when (action) {
                AccessibilityNodeInfo.ACTION_ACCESSIBILITY_FOCUS -> {
                    if (accessFocus != virtualId) {
                        val old = accessFocus
                        accessFocus = virtualId
                        if (old != View.NO_ID) sendVirtual(old, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUS_CLEARED)
                        surface.invalidate()
                        sendVirtual(virtualId, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUSED)
                    }
                    return true
                }
                AccessibilityNodeInfo.ACTION_CLEAR_ACCESSIBILITY_FOCUS -> {
                    if (accessFocus == virtualId) {
                        accessFocus = View.NO_ID
                        surface.invalidate()
                        sendVirtual(virtualId, AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUS_CLEARED)
                    }
                    return true
                }
            }
            val node = tree().firstOrNull { it.id.toInt() == virtualId } ?: return false
            val name = node.actionName(action) ?: return false
            if (action == AccessibilityNodeInfo.ACTION_CLICK && (node.states and 2L != 0L || node.actions and Node.FLAG_PRESS == 0L)) {
                return false
            }
            if (action == AccessibilityNodeInfo.ACTION_LONG_CLICK && (node.states and 2L != 0L || node.actions and Node.FLAG_LONG_PRESS == 0L)) {
                return false
            }
            if (action == AccessibilityNodeInfo.ACTION_FOCUS && (node.states and 1L == 0L || node.actions and Node.FLAG_FOCUS == 0L)) {
                return false
            }
            val r = Go.ask(Event.accessibilityAction(wid, virtualId.toLong(), name)) ?: return false
            val handled = AccessibilityActionReply(r).handled
            if (handled) {
                when (action) {
                    AccessibilityNodeInfo.ACTION_CLICK -> sendVirtual(virtualId, AccessibilityEvent.TYPE_VIEW_CLICKED)
                    AccessibilityNodeInfo.ACTION_LONG_CLICK -> sendVirtual(virtualId, AccessibilityEvent.TYPE_VIEW_LONG_CLICKED)
                    AccessibilityNodeInfo.ACTION_FOCUS -> {
                        surface.requestFocus()
                        if (inputFocus != virtualId) {
                            inputFocus = virtualId
                            sendVirtual(virtualId, AccessibilityEvent.TYPE_VIEW_FOCUSED)
                        }
                    }
                    else -> if (name == "scrollUp" || name == "scrollDown" || name == "scrollLeft" || name == "scrollRight") {
                        sendVirtual(virtualId, AccessibilityEvent.TYPE_VIEW_SCROLLED)
                    }
                }
            }
            return handled
        }
    }

    companion object {
        /**
         * How long a window waits for Go's first frame before it shows all
         * the same: with the splash (MyGoActivity.holdSplash), or with a
         * surface Go has not drawn on yet.
         */
        const val FIRST_FRAME_WAIT_MS = 4000L

        /** How long the frames stay in the window after its last view went, which may be back. */
        private const val LEAVE_AFTER_MS = 1000L

        /** How many windows ask for the fastest refresh (asksFastest). */
        private var fastAsked = 0

        // A TV remote's OK is DPAD_CENTER, as a game pad's A is once Go
        // leaves it (the system's fallback): Enter, as Android's
        // KeyEvent.isConfirmKey takes them both.
        private val keyNames = mapOf(
            KeyEvent.KEYCODE_ENTER to "Enter", KeyEvent.KEYCODE_NUMPAD_ENTER to "Enter", KeyEvent.KEYCODE_DPAD_CENTER to "Enter",
            KeyEvent.KEYCODE_ESCAPE to "Escape", KeyEvent.KEYCODE_DEL to "Backspace",
            KeyEvent.KEYCODE_TAB to "Tab", KeyEvent.KEYCODE_SPACE to "Space", KeyEvent.KEYCODE_FORWARD_DEL to "Delete",
            KeyEvent.KEYCODE_MOVE_HOME to "Home", KeyEvent.KEYCODE_MOVE_END to "End", KeyEvent.KEYCODE_PAGE_UP to "PageUp",
            KeyEvent.KEYCODE_PAGE_DOWN to "PageDown", KeyEvent.KEYCODE_DPAD_LEFT to "ArrowLeft",
            KeyEvent.KEYCODE_DPAD_RIGHT to "ArrowRight", KeyEvent.KEYCODE_DPAD_UP to "ArrowUp", KeyEvent.KEYCODE_DPAD_DOWN to "ArrowDown",
        )

        internal fun keyName(code: Int, flags: Int, keyChar: Int, isModifier: Boolean = false): String? = when {
            // KEYCODE_NUMPAD_ENTER already delivers "Enter"; drop Android's
            // synthetic KEYCODE_ENTER fallback when Go leaves it unhandled (#4441).
            code == KeyEvent.KEYCODE_ENTER && flags and KeyEvent.FLAG_FALLBACK != 0 -> null
            code in KeyEvent.KEYCODE_F1..KeyEvent.KEYCODE_F12 -> "F${code - KeyEvent.KEYCODE_F1 + 1}"
            // Told by its place alone, as on the desktop.
            isModifier -> ""
            else -> keyNames[code] ?: keyChar.takeIf { it > 0 }?.let { String(Character.toChars(it)) }
        }
    }
}

/**
 * Dispatches a window-content-changed accessibility event with
 * [AccessibilityEvent.CONTENT_CHANGE_TYPE_SUBTREE] when accessibility is
 * enabled, so Android's AccessibilityCache clears cached virtual descendants
 * under the surface instead of refreshing only the host node.
 */
internal inline fun notifyAccessibilityContentChanged(
    enabled: Boolean,
    send: (eventType: Int, changeTypes: Int) -> Unit,
) {
    if (!enabled) return
    send(AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED, AccessibilityEvent.CONTENT_CHANGE_TYPE_SUBTREE)
}

internal data class CollectionSpec(
    val rowCount: Int,
    val columnCount: Int,
    val hierarchical: Boolean,
    val selectionMode: Int,
)

internal data class CollectionItemSpec(
    val rowIndex: Int,
    val rowSpan: Int,
    val columnIndex: Int,
    val columnSpan: Int,
    val heading: Boolean,
    val selected: Boolean,
)

/** An element of native UI, as Go encodes it (AccessibilityTree). */
class Node(
    val id: Long, val parent: Long, val role: Long, val label: String, val value: String, val hint: String,
    val x: Double, val y: Double, val w: Double, val h: Double,
    val vx: Double, val vy: Double, val vw: Double, val vh: Double,
    val states: Long, val actions: Long, val order: Long = 0L,
    val posInSet: Long = 0L, val setSize: Long = 0L,
) {
    val isScrollable: Boolean
        get() = actions and FLAG_SCROLL_ANY != 0L

    val isContainer: Boolean
        get() = when (role) {
            11L, 12L, 17L, 21L, 25L, 38L, 39L, 53L, 54L -> true
            else -> false
        }

    val isCollection: Boolean
        get() = when (role) {
            11L, 17L, 21L, 25L, 38L, 53L, 54L -> true
            else -> false
        }

    val isCollectionItem: Boolean
        get() = when (role) {
            18L, 22L, 26L, 27L, 40L, 41L, 42L -> true
            else -> false
        }

    private val isHorizontalOnlyScroll: Boolean
        get() = actions and (FLAG_SCROLL_LEFT or FLAG_SCROLL_RIGHT) != 0L &&
            actions and (FLAG_SCROLL_UP or FLAG_SCROLL_DOWN) == 0L

    val className: String
        get() = when (role) {
            1L -> "android.widget.TextView"
            2L, 16L, 18L, 28L, 31L, 33L, 36L, 40L -> "android.widget.Button"
            4L, 41L -> "android.widget.CheckBox"
            5L, 42L -> "android.widget.RadioButton"
            6L -> "android.widget.Switch"
            7L -> "android.widget.SeekBar"
            8L -> "android.widget.ProgressBar"
            9L -> "android.widget.EditText"
            10L -> "android.widget.ImageView"
            11L -> "android.widget.ListView"
            12L -> if (isHorizontalOnlyScroll) "android.widget.HorizontalScrollView" else "android.widget.ScrollView"
            21L, 53L, 54L -> "android.widget.GridView"
            else -> "android.view.View"
        }

    val isCheckable: Boolean
        get() = when (role) {
            4L, 5L, 6L, 31L, 41L, 42L -> true
            else -> false
        }

    val isChecked: Boolean
        get() = isCheckable && states and 4L != 0L

    // Go encodes the choice among tabs, tree items, rows, list items and cells
    // in AccessChecked (4) rather than AccessSelected (16) (ui.platformChoice,
    // mobile.BottomBar): report it as selected on non-checkable roles so
    // TalkBack announces it.
    val isSelected: Boolean
        get() = states and 16L != 0L || (!isCheckable && states and 4L != 0L)

    internal fun collectionInfo(children: List<Node>): CollectionSpec? {
        if (!isCollection) return null
        val count = when {
            setSize > 0L -> setSize.toInt()
            else -> children.firstOrNull { it.setSize > 0L }?.setSize?.toInt()
                ?: children.count { it.isCollectionItem }
        }
        if (count <= 0) return null
        val horizontal = (role == 17L && states and STATE_VERTICAL == 0L) || states and STATE_HORIZONTAL != 0L
        val selectionMode = when {
            states and STATE_MULTISELECTABLE != 0L -> AccessibilityNodeInfoCompat.CollectionInfoCompat.SELECTION_MODE_MULTIPLE
            states and STATE_SELECTABLE != 0L -> AccessibilityNodeInfoCompat.CollectionInfoCompat.SELECTION_MODE_SINGLE
            else -> AccessibilityNodeInfoCompat.CollectionInfoCompat.SELECTION_MODE_NONE
        }
        return CollectionSpec(
            rowCount = if (horizontal) 1 else count,
            columnCount = if (horizontal) count else 1,
            hierarchical = role == 25L || role == 54L,
            selectionMode = selectionMode,
        )
    }

    internal fun collectionItemInfo(parent: Node?): CollectionItemSpec? {
        if (!isCollectionItem || posInSet <= 0L) return null
        val index = (posInSet - 1L).toInt()
        val horizontal = (role == 18L && (parent == null || parent.states and STATE_VERTICAL == 0L)) ||
            (parent != null && parent.states and STATE_HORIZONTAL != 0L)
        return CollectionItemSpec(
            rowIndex = if (horizontal) 0 else index,
            rowSpan = 1,
            columnIndex = if (horizontal) index else 0,
            columnSpan = 1,
            heading = false,
            selected = isSelected,
        )
    }

    fun actionName(action: Int): String? = when (action) {
        AccessibilityNodeInfo.ACTION_SCROLL_FORWARD -> when {
            actions and FLAG_INCREMENT != 0L -> "increment"
            actions and FLAG_SCROLL_DOWN != 0L -> "scrollDown"
            actions and FLAG_SCROLL_RIGHT != 0L -> "scrollRight"
            else -> null
        }
        AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD -> when {
            actions and FLAG_DECREMENT != 0L -> "decrement"
            actions and FLAG_SCROLL_UP != 0L -> "scrollUp"
            actions and FLAG_SCROLL_LEFT != 0L -> "scrollLeft"
            else -> null
        }
        else -> Companion.actionName(action)
    }

    companion object {
        // platform.AccessActions bit masks.
        internal const val FLAG_PRESS = 1L
        internal const val FLAG_FOCUS = 2L
        internal const val FLAG_INCREMENT = 4L
        internal const val FLAG_DECREMENT = 8L
        internal const val FLAG_SET_VALUE = 16L
        internal const val FLAG_SCROLL_INTO_VIEW = 32L
        internal const val FLAG_EXPAND = 64L
        internal const val FLAG_SCROLL_UP = 128L
        internal const val FLAG_SCROLL_DOWN = 256L
        internal const val FLAG_SCROLL_LEFT = 512L
        internal const val FLAG_SCROLL_RIGHT = 1024L
        internal const val FLAG_LONG_PRESS = 2048L
        internal const val FLAG_SCROLL_ANY = FLAG_SCROLL_UP or FLAG_SCROLL_DOWN or FLAG_SCROLL_LEFT or FLAG_SCROLL_RIGHT

        // platform.AccessStates bit masks used by collections.
        internal const val STATE_SELECTABLE = 1L shl 9
        internal const val STATE_MULTISELECTABLE = 1L shl 11
        internal const val STATE_VERTICAL = 1L shl 18
        internal const val STATE_HORIZONTAL = 1L shl 21

        // Android's AccessibilityNodeInfo action IDs, as constants so unit tests
        // can check the mapping without Android's framework stubs.
        internal const val ACTION_SHOW_ON_SCREEN_ID = 0x01020036
        internal const val ACTION_SCROLL_UP_ID = 0x01020038
        internal const val ACTION_SCROLL_LEFT_ID = 0x01020039
        internal const val ACTION_SCROLL_DOWN_ID = 0x0102003a
        internal const val ACTION_SCROLL_RIGHT_ID = 0x0102003b

        fun actionName(action: Int): String? = when (action) {
            AccessibilityNodeInfo.ACTION_CLICK -> "press"
            AccessibilityNodeInfo.ACTION_LONG_CLICK -> "longPress"
            AccessibilityNodeInfo.ACTION_FOCUS -> "focus"
            AccessibilityNodeInfo.ACTION_SCROLL_FORWARD -> "increment"
            AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD -> "decrement"
            ACTION_SHOW_ON_SCREEN_ID -> "scrollIntoView"
            ACTION_SCROLL_UP_ID -> "scrollUp"
            ACTION_SCROLL_DOWN_ID -> "scrollDown"
            ACTION_SCROLL_LEFT_ID -> "scrollLeft"
            ACTION_SCROLL_RIGHT_ID -> "scrollRight"
            AccessibilityNodeInfo.ACTION_EXPAND -> "expand"
            AccessibilityNodeInfo.ACTION_COLLAPSE -> "collapse"
            else -> null
        }

        /** The frontmost visible node containing (x, y) in DIPs, or View.NO_ID (-1). */
        fun hitTest(nodes: List<Node>, x: Double, y: Double): Int {
            val parents = HashSet<Long>()
            for (n in nodes) {
                if (n.parent != 0L) parents.add(n.parent)
            }
            var best: Node? = null
            for (n in nodes) {
                if (n.isContainer && n.id in parents) continue
                if (n.states and 1024L != 0L) continue
                if (n.vw <= 0.0 || n.vh <= 0.0) continue
                if (x >= n.vx && x < n.vx + n.vw && y >= n.vy && y < n.vy + n.vh) {
                    if (best == null || n.order >= best.order) best = n
                }
            }
            return best?.id?.toInt() ?: View.NO_ID
        }

        fun decode(b: ByteArray): List<Node> {
            val r = WireReader(b)
            val out = ArrayList<Node>()
            while (true) {
                val id = r.int()
                if (id == 0L) break
                val parent = r.int()
                val role = r.int()
                val label = r.string()
                val value = r.string()
                val hint = r.string()
                val x = r.float()
                val y = r.float()
                val w = r.float()
                val h = r.float()
                val vx = r.float()
                val vy = r.float()
                val vw = r.float()
                val vh = r.float()
                val states = r.int()
                val actions = r.int()
                r.int() // the level
                val order = r.int()
                val posInSet = r.int()
                val setSize = r.int()
                // The place of a view under the surface, which TalkBack finds
                // on its own among the window's views.
                if (r.int() != 0L) continue
                val n = Node(id, parent, role, label, value, hint, x, y, w, h, vx, vy, vw, vh, states, actions, order, posInSet, setSize)
                // Groups without a name hold others, which TalkBack reads.
                if (n.role == 0L && n.label.isEmpty() && n.value.isEmpty()) continue
                out.add(n)
            }
            return out
        }
    }
}

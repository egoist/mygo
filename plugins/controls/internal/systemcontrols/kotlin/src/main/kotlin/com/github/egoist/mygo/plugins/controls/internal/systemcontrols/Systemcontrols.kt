// The controls on Android: Material Components', and the system's dialog
// for a date.

package com.github.egoist.mygo.plugins.controls.internal.systemcontrols

import android.app.DatePickerDialog
import android.content.Context
import android.content.res.Configuration
import android.os.LocaleList
import android.text.TextUtils
import android.util.TypedValue
import android.view.ContextThemeWrapper
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout
import com.google.android.material.button.MaterialButton
import com.google.android.material.button.MaterialButtonToggleGroup
import com.google.android.material.color.DynamicColors
import com.google.android.material.materialswitch.MaterialSwitch
import com.google.android.material.slider.LabelFormatter
import dev.mygo.Native
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale
import com.google.android.material.R as M
import com.google.android.material.slider.Slider as MaterialSlider

fun makeButton(): Button = SystemButton()
fun makeSwitch(): Switch = SystemSwitch()
fun makeSlider(): Slider = SystemSlider()
fun makeSegmented(): Segmented = SystemSegmented()
fun makeDatePicker(): DatePicker = SystemDatePicker()

/**
 * A control of Material Components, in a view that keeps what it shows: one
 * takes its colors and sizes from the theme as it is made, and the activity
 * stays as the system turns dark or its text grows, so it is made again then.
 * It is first made as it is measured, once it was told all it shows.
 */
private abstract class Control<V : View> : FrameLayout(Native.context) {
    /** The control shown, once made (follow). */
    protected var view: V? = null
        private set
    private var made: Setting? = null

    init { clipChildren = false }

    /** Makes the control, showing what this keeps. */
    protected abstract fun make(context: Context): V

    /** Makes the control where it is not, or where what its theme depends on changed. */
    private fun follow() {
        // The activity's, which has the app's own choice of light or dark.
        val c = (Native.activity ?: Native.context).resources.configuration
        val s = Setting(c.uiMode and Configuration.UI_MODE_NIGHT_MASK, c.fontScale, c.densityDpi, c.locales)
        if (s == made) return
        made = s
        val v = make(themed(s, c))
        removeAllViews()
        addView(v, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        view = v
    }

    /** Makes the control again, if it was, as what this keeps makes another of it. */
    protected fun remake() {
        if (view == null) return
        made = null
        follow()
    }

    override fun onMeasure(w: Int, h: Int) {
        if (view == null) follow()
        super.onMeasure(w, h)
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        follow()
    }

    override fun onConfigurationChanged(c: Configuration) {
        super.onConfigurationChanged(c)
        follow()
    }

    open fun close() {}
}

/** What of the configuration a control's theme depends on. */
private data class Setting(val night: Int, val fontScale: Float, val density: Int, val locales: LocaleList)

/** The context of the controls of the last setting, whose theme and drawables they share. */
private var theme: Pair<Setting, Context>? = null

private fun themed(s: Setting, c: Configuration): Context {
    theme?.let { if (it.first == s) return it.second }
    val base = ContextThemeWrapper(Native.context.createConfigurationContext(c), M.style.Theme_Material3_DayNight_NoActionBar)
    return DynamicColors.wrapContextIfAvailable(base).also { theme = s to it }
}

private class SystemButton : Control<MaterialButton>(), Button {
    private var look = Look.STANDARD
    private var large = false
    private var title = ""
    private var press: (() -> Unit)? = null

    override fun make(context: Context): MaterialButton {
        val prominent = look == Look.PROMINENT || look == Look.PROMINENT_GLASS
        val b = MaterialButton(context, null, if (prominent) M.attr.materialButtonStyle else M.attr.materialButtonTonalStyle)
        if (large) {
            // Material's medium size: 56 high, between the insets.
            val d = context.resources.displayMetrics
            fun dip(v: Int) = (v * d.density + 0.5f).toInt()
            b.minHeight = dip(56) + b.insetTop + b.insetBottom
            b.setPaddingRelative(dip(24), b.paddingTop, dip(24), b.paddingBottom)
            b.setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
        }
        b.text = title
        b.setOnClickListener { press?.invoke() }
        return b
    }

    override fun setLook(look: Look, large: Boolean) {
        if (look == this.look && large == this.large) return
        this.look = look
        this.large = large
        remake()
    }

    /** Android has no SF Symbols: the title shows, alone. */
    override fun setTitle(title: String, symbol: String, iconOnly: Boolean) {
        this.title = title
        view?.text = title
    }

    override fun onPress(f: () -> Unit) { press = f }
}

private class SystemSwitch : Control<MaterialSwitch>(), Switch {
    private var on = false
    private var label = ""
    private var change: ((Boolean) -> Unit)? = null

    override fun make(context: Context) = MaterialSwitch(context).apply {
        isChecked = on
        contentDescription = label
        setOnCheckedChangeListener { _, checked ->
            // What setOn sets is kept first.
            if (checked != on) {
                on = checked
                change?.invoke(checked)
            }
        }
    }

    override fun setLabel(label: String) {
        this.label = label
        view?.contentDescription = label
    }

    override fun setOn(on: Boolean) {
        this.on = on
        view?.isChecked = on
    }

    override fun onChange(f: (Boolean) -> Unit) { change = f }
}

private class SystemSlider : Control<MaterialSlider>(), Slider {
    private var range = 0f to 1f
    private var value = 0f
    private var change: ((Double) -> Unit)? = null

    override fun make(context: Context) = MaterialSlider(context).apply {
        labelBehavior = LabelFormatter.LABEL_GONE
        show(this)
        addOnChangeListener { _, v, user ->
            if (user) {
                this@SystemSlider.value = v
                change?.invoke(v.toDouble())
            }
        }
    }

    /** Shows the range and the value, which it refuses outside of it. */
    private fun show(s: MaterialSlider) {
        s.value = s.valueFrom // within any range, as it changes
        s.valueFrom = range.first
        s.valueTo = range.second
        s.value = value.coerceIn(range.first, range.second)
    }

    override fun setRange(lo: Double, hi: Double) {
        range = sliderRange(lo, hi)
        view?.let(::show)
    }

    override fun setValue(value: Double) {
        this.value = value.toFloat()
        view?.let(::show)
    }

    override fun onChange(f: (Double) -> Unit) { change = f }
}

/** A range a slider takes: one that is not empty, as floats. */
internal fun sliderRange(lo: Double, hi: Double): Pair<Float, Float> {
    val a = lo.toFloat()
    val b = hi.toFloat()
    return if (a.isFinite() && b.isFinite() && a < b) a to b else 0f to 1f
}

private class SystemSegmented : Control<MaterialButtonToggleGroup>(), Segmented {
    private var labels = emptyList<String>()
    private var selected = -1
    private var change: ((Long) -> Unit)? = null

    override fun make(context: Context): MaterialButtonToggleGroup {
        val g = MaterialButtonToggleGroup(context)
        // It rounds its ends as it is measured, before a parent gives it this.
        g.layoutDirection = context.resources.configuration.layoutDirection
        g.isSingleSelection = true
        g.isSelectionRequired = true
        // As wide as each other, and each as its label.
        g.isMeasureWithLargestChildEnabled = true
        for (label in labels) {
            val b = MaterialButton(context, null, M.attr.materialButtonOutlinedStyle)
            b.id = View.generateViewId()
            b.text = label
            b.maxLines = 1
            b.ellipsize = TextUtils.TruncateAt.END
            g.addView(b, LinearLayout.LayoutParams(0, LayoutParams.WRAP_CONTENT, 1f))
        }
        show(g)
        g.addOnButtonCheckedListener { group, id, checked ->
            val i = group.indexOfChild(group.findViewById(id))
            // What setSelected sets is kept first.
            if (checked && i != selected) {
                selected = i
                change?.invoke(i.toLong())
            }
        }
        return g
    }

    private fun show(g: MaterialButtonToggleGroup) {
        val b = g.getChildAt(selected)
        if (b == null) g.clearChecked() else g.check(b.id)
    }

    override fun setLabels(labels: List<String>) {
        this.labels = labels
        remake()
    }

    override fun setSelected(index: Long) {
        selected = if (index in labels.indices) index.toInt() else -1
        view?.let(::show)
    }

    override fun onChange(f: (Long) -> Unit) { change = f }
}

/** A button showing the day, which opens the system's dialog to choose another. */
private class SystemDatePicker : Control<MaterialButton>(), DatePicker {
    private var day = LocalDate.now()
    private var change: ((Instant) -> Unit)? = null
    private var dialog: DatePickerDialog? = null

    override fun make(context: Context) = MaterialButton(context, null, M.attr.materialButtonOutlinedStyle).apply {
        text = dayText(day, context.resources.configuration.locales[0])
        setOnClickListener { choose() }
    }

    private fun choose() {
        val activity = Native.activity ?: return
        if (dialog?.isShowing == true) return
        dialog = DatePickerDialog(activity, { _, year, month, date ->
            val d = LocalDate.of(year, month + 1, date)
            if (d != day) {
                show(d)
                change?.invoke(noon(d))
            }
        }, day.year, day.monthValue - 1, day.dayOfMonth).apply {
            setOnDismissListener { dialog = null }
            show()
        }
    }

    private fun show(d: LocalDate) {
        day = d
        view?.let { it.text = dayText(d, it.resources.configuration.locales[0]) }
    }

    override fun setDate(date: Instant) = show(dayOf(date))
    override fun onChange(f: (Instant) -> Unit) { change = f }
    override fun close() { dialog?.dismiss() }
}

/** A day crosses as its noon in UTC. */
internal fun noon(d: LocalDate): Instant = d.atTime(LocalTime.NOON).toInstant(ZoneOffset.UTC)
internal fun dayOf(t: Instant): LocalDate = t.atZone(ZoneOffset.UTC).toLocalDate()

internal fun dayText(d: LocalDate, locale: Locale): String =
    DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale).format(d)

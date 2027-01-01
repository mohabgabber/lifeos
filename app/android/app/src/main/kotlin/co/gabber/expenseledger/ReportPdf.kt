package co.gabber.expenseledger

import android.graphics.Color
import android.graphics.Paint
import android.graphics.Typeface
import android.graphics.pdf.PdfDocument
import android.text.Layout
import android.text.StaticLayout
import android.text.TextPaint
import java.io.ByteArrayOutputStream

// Render the scoped report locally, without a web view or a temporary file.
internal fun reportPdf(rows: List<List<String>>, reading: Boolean = false): ByteArray {
    val ink = Color.rgb(27, 43, 56)
    val accent = Color.rgb(15, 107, 82)
    val rule = Paint().apply { color = Color.rgb(223, 231, 235) }
    fun style(size: Float, color: Int, bold: Boolean = false) = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
        textSize = size
        this.color = color
        typeface = if (bold) Typeface.DEFAULT_BOLD else Typeface.DEFAULT
    }
    val title = style(17f, ink, true)
    val heading = style(12f, accent, true)
    val body = style(10f, ink)
    val value = style(10f, ink, true)
    fun block(text: String, paint: TextPaint, width: Int, right: Boolean = false): StaticLayout {
        val label = text.replace('\n', ' ').replace('\r', ' ')
        return StaticLayout.Builder.obtain(label, 0, label.length, paint, width)
            .setAlignment(if (right) Layout.Alignment.ALIGN_OPPOSITE else Layout.Alignment.ALIGN_NORMAL)
            .setIncludePad(false)
            .build()
    }
    val pdf = PdfDocument()
    var number = 0
    fun newPage(): PdfDocument.Page {
        number++
        val page = pdf.startPage(PdfDocument.PageInfo.Builder(595, 842, number).create())
        page.canvas.drawText(if (reading) "Newsroom" else "LifeOS   /   Finance", 38f, 48f, title)
        page.canvas.drawText(if (reading) "Page $number" else "Report   ·   $number", 488f, 48f, body)
        page.canvas.drawLine(38f, 62f, 557f, 62f, rule)
        return page
    }
    var page = newPage()
    var y = 77f
    try {
        for (row in rows) {
            val section = row.size == 1
            val label = block(row.first(), if (section) heading else body, if (section || reading) 519 else 238)
            val amount = if (reading) null else row.getOrNull(1)?.let { block(it, value, 264, true) }
            val height = maxOf(label.height, amount?.height ?: 0) + if (section) 18 else 12
            if (y + height + (if (section) 24 else 0) > 804) {
                pdf.finishPage(page)
                page = newPage()
                y = 77f
            }
            val canvas = page.canvas
            canvas.save()
            canvas.translate(38f, y + if (section) 9f else 5f)
            label.draw(canvas)
            if (amount != null) {
                canvas.translate(255f, 0f)
                amount.draw(canvas)
            }
            canvas.restore()
            y += height
            if (!reading || section) canvas.drawLine(38f, y, 557f, y, rule)
        }
    } finally {
        pdf.finishPage(page)
    }
    return try {
        ByteArrayOutputStream().use { output ->
            pdf.writeTo(output)
            output.toByteArray()
        }
    } finally {
        pdf.close()
    }
}

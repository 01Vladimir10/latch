package app.latch.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.sp

/** The desktop app's colours. */
@Immutable
class Palette(
    val dark: Boolean,
    val bg: Color,
    val raised: Color,
    val field: Color,
    val text: Color,
    val text2: Color,
    val text3: Color,
    val line: Color,
    val hover: Color,
    val blue: Color,
    val blueText: Color,
    val red: Color,
    val redSoft: Color,
    val star: Color,
    /** Background and text per tag colour. */
    val tags: List<Pair<Color, Color>>,
)

private fun c(argb: Long) = Color(argb)

// Tag order as in util.ts: blue, green, orange, purple, pink, yellow, red, brown, gray.
private val light = Palette(
    false, c(0xFFFFFFFF), c(0xFFFFFFFF), c(0xFFF7F6F4), c(0xFF37352F), c(0xB337352F), c(0x9E37352F), c(0x1A37352F), c(0x0F37352F),
    c(0xFF2383E2), c(0xFF1A6FC4), c(0xFFD44C47), c(0x1AEB5757), c(0xFFCB912F),
    listOf(
        c(0xFFD3E5EF) to c(0xFF1F4B66), c(0xFFDBEDDB) to c(0xFF28533C), c(0xFFFADEC9) to c(0xFF74401C),
        c(0xFFE8DEEE) to c(0xFF56356E), c(0xFFF5E0E9) to c(0xFF6F2C4E), c(0xFFFDECC8) to c(0xFF66490F),
        c(0xFFFFE2DD) to c(0xFF7B2F28), c(0xFFEEE0DA) to c(0xFF6B4031), c(0xFFEBEAE8) to c(0xFF55534E),
    ),
)
private val dark = Palette(
    true, c(0xFF191919), c(0xFF252525), c(0xFF262626), c(0xD6FFFFFF), c(0x9EFFFFFF), c(0x85FFFFFF), c(0x17FFFFFF), c(0x0EFFFFFF),
    c(0xFF2383E2), c(0xFF5BA7EE), c(0xFFEA6F6A), c(0x29EB5757), c(0xFFE0B052),
    listOf(
        c(0xFF1D3C50) to c(0xFFBCDCEE), c(0xFF24432F) to c(0xFFBFE0CB), c(0xFF5F3A1F) to c(0xFFF0CDB2),
        c(0xFF432C52) to c(0xFFDCC8EA), c(0xFF50293B) to c(0xFFEFC7D8), c(0xFF56431D) to c(0xFFEFDCAE),
        c(0xFF582A26) to c(0xFFF5C6C1), c(0xFF4C3228) to c(0xFFE6C9BD), c(0xFF3A3A3A) to c(0xFFD5D5D5),
    ),
)

val LocalPalette = staticCompositionLocalOf { light }

/** A stable colour per name, the same one as on the desktop. */
fun Palette.tag(name: String): Pair<Color, Color> {
    var h = 0x811c9dc5.toInt() // FNV-1a
    for (cp in name.lowercase().codePoints().toArray()) h = (h xor cp) * 0x01000193
    return tags[((h xor (h ushr 15)).toUInt() % tags.size.toUInt()).toInt()]
}

@Composable
fun LatchTheme(content: @Composable () -> Unit) {
    val p = if (isSystemInDarkTheme()) dark else light
    val scheme = (if (p.dark) darkColorScheme() else lightColorScheme()).copy(
        primary = p.blue, onPrimary = Color.White, background = p.bg, onBackground = p.text, surface = p.bg, onSurface = p.text,
        onSurfaceVariant = p.text2, surfaceContainerHigh = p.raised, surfaceContainerHighest = p.field, outline = p.text3, error = p.red,
    )
    CompositionLocalProvider(LocalPalette provides p) {
        MaterialTheme(colorScheme = scheme) {
            CompositionLocalProvider(LocalTextStyle provides TextStyle(color = p.text, fontSize = 15.sp, lineHeight = 21.sp), content = content)
        }
    }
}

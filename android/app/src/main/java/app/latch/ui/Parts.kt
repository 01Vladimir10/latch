package app.latch.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.latch.Account
import kotlin.math.ceil

@Composable
fun IconButton(icon: ImageVector, label: String, modifier: Modifier = Modifier, tint: Color = LocalPalette.current.text2, onClick: () -> Unit) {
    Box(
        modifier.size(48.dp).clip(RoundedCornerShape(10.dp)).clickable(onClickLabel = label, role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) { Icon(icon, label, Modifier.size(22.dp), tint = tint) }
}

enum class Kind { Primary, Normal, Quiet, Danger }

@Composable
fun Button(
    text: String,
    modifier: Modifier = Modifier,
    kind: Kind = Kind.Normal,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    val p = LocalPalette.current
    val shape = RoundedCornerShape(8.dp)
    val color = when (kind) {
        Kind.Primary -> Color.White
        Kind.Danger -> p.red
        Kind.Quiet -> p.blueText
        Kind.Normal -> p.text
    }.let { if (enabled) it else it.copy(alpha = it.alpha * 0.5f) }
    Row(
        modifier
            .clip(shape)
            .background(if (kind == Kind.Primary) p.blue.copy(alpha = if (enabled) 1f else 0.5f) else Color.Transparent)
            .then(if (kind == Kind.Normal || kind == Kind.Danger) Modifier.border(1.dp, p.line, shape) else Modifier)
            .clickable(enabled, role = Role.Button, onClick = onClick)
            .defaultMinSize(minHeight = 48.dp)
            .padding(horizontal = 16.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            Icon(icon, null, Modifier.size(18.dp), tint = color)
            Spacer(Modifier.width(8.dp))
        }
        Text(text, color = color, fontWeight = FontWeight.Medium, textAlign = TextAlign.Center)
    }
}

@Composable
fun Field(
    value: String,
    onChange: (String) -> Unit,
    label: String,
    modifier: Modifier = Modifier,
    placeholder: String = "",
    icon: ImageVector? = null,
    showLabel: Boolean = true,
    singleLine: Boolean = true,
    minLines: Int = 1,
    options: KeyboardOptions = KeyboardOptions.Default,
    actions: KeyboardActions = KeyboardActions.Default,
    style: TextStyle = TextStyle.Default,
    transform: VisualTransformation = VisualTransformation.None,
    content: ContentType? = null,
    end: @Composable () -> Unit = {},
) {
    val p = LocalPalette.current
    BasicTextField(
        value, onChange,
        modifier.fillMaxWidth().then(if (content != null) Modifier.semantics { contentType = content } else Modifier),
        textStyle = TextStyle(color = p.text, fontSize = 16.sp, lineHeight = 22.sp).merge(style),
        singleLine = singleLine, minLines = minLines, keyboardOptions = options, keyboardActions = actions, visualTransformation = transform,
        cursorBrush = SolidColor(p.blue),
        decorationBox = { inner ->
            Column {
                // Inside the field, so that screen readers know it is its label.
                if (showLabel) Text(label, Modifier.padding(bottom = 6.dp), color = p.text2, fontSize = 13.sp)
                Row(
                    Modifier.clip(RoundedCornerShape(8.dp)).background(p.field).border(1.dp, p.line, RoundedCornerShape(8.dp))
                        .defaultMinSize(minHeight = 48.dp).padding(start = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (icon != null) {
                        Icon(icon, null, Modifier.size(18.dp), tint = p.text3)
                        Spacer(Modifier.width(10.dp))
                    }
                    Box(Modifier.weight(1f).padding(vertical = 12.dp).padding(end = 12.dp)) {
                        if (value.isEmpty()) Text(placeholder, color = p.text3, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        inner()
                    }
                    end()
                }
            }
        },
    )
}

@Composable
fun AccountIcon(account: Account, size: Dp = 40.dp) {
    val p = LocalPalette.current
    val context = LocalContext.current
    val shape = RoundedCornerShape(size * 0.24f)
    if (account.icon.isNotEmpty()) {
        Box(Modifier.size(size), contentAlignment = Alignment.Center) { Text(account.icon, fontSize = (size.value * 0.68f).sp, lineHeight = size.value.sp) }
        return
    }
    val brand = remember(account.issuer) { Brands.get(context).find(account.issuer) }
    if (brand != null) {
        val plain = if (p.dark) brand.luminance < 0.08f else brand.luminance > 0.6f || brand.luminance < 0.01f
        Box(
            Modifier.size(size).clip(shape).background(if (plain) p.hover else brand.color.copy(alpha = 0.12f)),
            contentAlignment = Alignment.Center,
        ) { Icon(brand.image, null, Modifier.size(size * 0.56f), tint = if (plain) p.text else brand.color) }
        return
    }
    val name = account.title.ifEmpty { "?" }
    val (bg, fg) = p.tag(name)
    Box(Modifier.size(size).clip(shape).background(bg), contentAlignment = Alignment.Center) {
        Text(String(Character.toChars(name.codePointAt(0))).uppercase(), color = fg, fontSize = (size.value * 0.44f).sp, fontWeight = FontWeight.SemiBold)
    }
}

/** Time left before a code changes. */
@Composable
fun Countdown(now: Long, validUntil: Long, period: Int, size: Dp = 20.dp) {
    val p = LocalPalette.current
    val left = ceil((validUntil - now) / 1000.0).toInt().coerceIn(0, period)
    val part by animateFloatAsState(left / period.toFloat(), tween(if (left == period) 0 else 1000, easing = LinearEasing), label = "countdown")
    val color = if (left <= 5) p.red else p.blue
    Canvas(Modifier.size(size).semantics { contentDescription = "$left seconds left" }) {
        val w = 2.5.dp.toPx()
        val stroke = Stroke(w, cap = StrokeCap.Round)
        val at = Offset(w / 2, w / 2)
        val box = Size(this.size.width - w, this.size.height - w)
        drawArc(p.line, 0f, 360f, false, at, box, style = stroke)
        drawArc(color, -90f, 360f * part, false, at, box, style = stroke)
    }
}

@Composable
fun Tag(name: String) {
    val (bg, fg) = LocalPalette.current.tag(name)
    Text(name, Modifier.clip(RoundedCornerShape(4.dp)).background(bg).padding(horizontal = 6.dp, vertical = 1.dp), color = fg, fontSize = 13.sp, maxLines = 1)
}

@Composable
fun Title(text: String, modifier: Modifier = Modifier) =
    Text(text, modifier.semantics { heading() }, fontSize = 26.sp, lineHeight = 32.sp, fontWeight = FontWeight.Bold)

@Composable
fun Muted(text: String, modifier: Modifier = Modifier, align: TextAlign? = null) =
    Text(text, modifier, color = LocalPalette.current.text2, textAlign = align)

@Composable
fun ErrorText(text: String, modifier: Modifier = Modifier) {
    val p = LocalPalette.current
    Row(modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(p.redSoft).padding(12.dp)) {
        Icon(Icons.TriangleAlert, null, Modifier.padding(top = 1.dp).size(18.dp), tint = p.red)
        Text(text, Modifier.padding(start = 10.dp))
    }
}

@Composable
fun Spinner(modifier: Modifier = Modifier) = CircularProgressIndicator(modifier.size(20.dp), color = LocalPalette.current.blue, strokeWidth = 2.dp)

@Composable
fun Line() = Box(Modifier.fillMaxWidth().height(1.dp).background(LocalPalette.current.line))

/** A page with a back button and a scrolling body. */
@Composable
fun Page(title: String, onBack: () -> Unit, actions: @Composable () -> Unit = {}, content: @Composable ColumnScope.() -> Unit) {
    Column(Modifier.fillMaxSize().safeDrawingPadding(), horizontalAlignment = Alignment.CenterHorizontally) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            IconButton(Icons.ArrowLeft, "Back", onClick = onBack)
            Text(
                title, Modifier.weight(1f).padding(start = 4.dp).semantics { heading() },
                fontSize = 18.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis,
            )
            actions()
        }
        Column(
            Modifier.widthIn(max = 640.dp).fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).padding(bottom = 32.dp),
            content = content,
        )
    }
}

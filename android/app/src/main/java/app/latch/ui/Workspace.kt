package app.latch.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.latch.Account
import app.latch.Code
import app.latch.Host
import app.latch.LatchViewModel
import app.latch.search
import kotlinx.coroutines.delay

private sealed interface Place {
    data object List : Place
    data class Details(val id: String) : Place
    data object Add : Place
    data object Settings : Place
    data object Trash : Place
    data object Password : Place
}

@Composable
fun Workspace(model: LatchViewModel, host: Host) {
    var place by remember { mutableStateOf<Place>(Place.List) }
    var query by remember { mutableStateOf("") }
    var filter by remember { mutableStateOf<String?>(null) } // a tag; "" = favorites
    val back = { place = if (place == Place.Trash || place == Place.Password) Place.Settings else Place.List }
    BackHandler(place != Place.List) { back() }
    BackHandler(place == Place.List && (query.isNotEmpty() || filter != null)) {
        query = ""
        filter = null
    }
    AnimatedContent(
        place, label = "place",
        transitionSpec = { (fadeIn(tween(160)) + slideInHorizontally(tween(160)) { if (targetState == Place.List) -it / 12 else it / 12 }) togetherWith fadeOut(tween(100)) },
    ) { at ->
        when (at) {
            Place.List -> Accounts(model, query, { query = it }, filter, { filter = it }) { place = it }
            is Place.Details -> DetailsPage(model, at.id, back)
            Place.Add -> AddPage(model, back)
            Place.Settings -> SettingsPage(model, host, back, { place = Place.Password }) { place = Place.Trash }
            Place.Password -> PasswordPage(model, back)
            Place.Trash -> TrashPage(model, back)
        }
    }
}

/** Current time, updated right after each full second. */
@Composable
fun rememberNow(): Long {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) {
        while (true) {
            now = System.currentTimeMillis()
            delay(1005 - now % 1000)
        }
    }
    return now
}

@Composable
private fun Accounts(
    model: LatchViewModel, query: String, onQuery: (String) -> Unit, filter: String?, onFilter: (String?) -> Unit, go: (Place) -> Unit,
) {
    val p = LocalPalette.current
    val now = rememberNow()
    val active = remember(model.accounts) { model.accounts.filter { it.deletedAt == 0L }.sortedWith(compareBy({ !it.favorite }, { it.title.lowercase() })) }
    val tags = remember(active) { active.flatMap { it.tags }.distinctBy { it.lowercase() }.sortedBy { it.lowercase() } }
    val shown = remember(active, query, filter) {
        search(active.filter { a -> filter == null || if (filter.isEmpty()) a.favorite else a.tags.any { it.equals(filter, true) } }, query)
    }
    // A tag can disappear while it is being shown.
    LaunchedEffect(tags, filter) { if (!filter.isNullOrEmpty() && tags.none { it.equals(filter, true) }) onFilter(null) }

    Box(Modifier.fillMaxSize().safeDrawingPadding(), contentAlignment = Alignment.TopCenter) {
        Column(Modifier.widthIn(max = 640.dp).fillMaxSize()) {
            Row(Modifier.padding(start = 20.dp, end = 8.dp, top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Title("Accounts", Modifier.weight(1f))
                IconButton(Icons.Lock, "Lock") { model.lock() }
                IconButton(Icons.Settings, "Settings") { go(Place.Settings) }
            }
            if (active.isNotEmpty()) Field(
                query, onQuery, "Search", Modifier.padding(horizontal = 20.dp, vertical = 8.dp), placeholder = "Search", icon = Icons.Search, showLabel = false,
                end = { if (query.isNotEmpty()) IconButton(Icons.X, "Clear search") { onQuery("") } },
            )
            if (model.sync.error.isNotEmpty() && !model.sync.passing) Row(
                Modifier.padding(horizontal = 20.dp, vertical = 4.dp).fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(p.redSoft)
                    .clickable { go(Place.Settings) }.padding(12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(Icons.TriangleAlert, null, Modifier.size(18.dp), tint = p.red)
                Text(if (model.sync.signedOut) "Sync is paused. Sign in to Google again" else "Sync needs you: ${model.sync.error}", Modifier.weight(1f).padding(horizontal = 10.dp))
                Icon(Icons.ChevronRight, null, Modifier.size(18.dp), tint = p.text3)
            }
            if (!model.sync.on && active.isNotEmpty()) Row(
                Modifier.padding(horizontal = 20.dp, vertical = 4.dp).fillMaxWidth().clip(RoundedCornerShape(8.dp)).background(p.field)
                    .clickable { go(Place.Settings) }.padding(12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(Icons.Smartphone, null, Modifier.size(18.dp), tint = p.text3)
                Text("Only on this phone. Turn on sync", Modifier.weight(1f).padding(horizontal = 10.dp), color = p.text2)
                Icon(Icons.ChevronRight, null, Modifier.size(18.dp), tint = p.text3)
            }
            if (tags.isNotEmpty() || active.any { it.favorite }) Row(
                Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 4.dp), Arrangement.spacedBy(8.dp),
            ) {
                Chip("All", filter == null) { onFilter(null) }
                if (active.any { it.favorite }) Chip("Favorites", filter == "") { onFilter("") }
                tags.forEach { t -> Chip(t, t.equals(filter, true)) { onFilter(t) } }
            }
            when {
                active.isEmpty() -> Empty("No accounts yet", if (model.sync.on) "Add one here or on another device. It shows up on all of them." else "Tap + to add your first one.")
                shown.isEmpty() -> Empty("Nothing found", "Try another word.")
                else -> LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = 4.dp, bottom = 96.dp)) {
                    items(shown, key = { it.id }) { a ->
                        Entry(a, model.codes[a.id], now, Modifier.animateItem(), onCopy = { model.copy(a) }, onNext = { model.next(a) }) { go(Place.Details(a.id)) }
                    }
                }
            }
        }
        Box(
            Modifier.align(Alignment.BottomEnd).padding(20.dp).shadow(6.dp, RoundedCornerShape(16.dp)).background(p.blue, RoundedCornerShape(16.dp))
                .clip(RoundedCornerShape(16.dp)).clickable(role = Role.Button) { go(Place.Add) }.size(56.dp),
            contentAlignment = Alignment.Center,
        ) { Icon(Icons.Plus, "Add account", tint = Color.White) }
    }
}

@Composable
private fun Empty(title: String, text: String) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 32.dp, vertical = 72.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Text(title, fontSize = 17.sp, fontWeight = FontWeight.SemiBold)
        Muted(text, Modifier.padding(top = 4.dp), TextAlign.Center)
    }
}

@Composable
private fun Chip(text: String, on: Boolean, onClick: () -> Unit) {
    val p = LocalPalette.current
    Text(
        text,
        Modifier.clip(RoundedCornerShape(8.dp)).background(if (on) p.text else p.hover).semantics { selected = on }
            .clickable(role = Role.Tab, onClick = onClick).padding(horizontal = 12.dp, vertical = 8.dp),
        color = if (on) p.bg.copy(alpha = 1f) else p.text2, fontSize = 14.sp, fontWeight = FontWeight.Medium, maxLines = 1,
    )
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun Entry(a: Account, code: Code?, now: Long, modifier: Modifier, onCopy: () -> Unit, onNext: () -> Unit, onOpen: () -> Unit) {
    val p = LocalPalette.current
    val haptic = LocalHapticFeedback.current
    Row(
        modifier.fillMaxWidth()
            .combinedClickable(onClickLabel = "Copy code", onLongClickLabel = "Open details", onLongClick = onOpen) {
                haptic.performHapticFeedback(HapticFeedbackType.Confirm)
                onCopy()
            }
            .defaultMinSize(minHeight = 76.dp).padding(start = 20.dp, end = 8.dp, top = 10.dp, bottom = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        AccountIcon(a)
        Column(Modifier.weight(1f).padding(horizontal = 14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(a.title, Modifier.weight(1f, fill = false), fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (a.subtitle.isNotEmpty()) Text(a.subtitle, Modifier.weight(1f, fill = false), color = p.text3, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (a.favorite) Icon(Icons.StarFilled, "Favorite", Modifier.size(13.dp), tint = p.star)
            }
            CodeText(code, 25)
        }
        if (a.counter) IconButton(Icons.RefreshCw, "Next code", onClick = onNext)
        else if (code != null) Countdown(now, code.validUntil, a.period)
        IconButton(Icons.Ellipsis, "Details of ${a.title}", tint = p.text3, onClick = onOpen)
    }
}

@Composable
fun CodeText(code: Code?, size: Int) {
    val p = LocalPalette.current
    Text(
        code?.spaced ?: "––– –––",
        // Read digit by digit.
        Modifier.semantics { if (code != null) contentDescription = code.code.toList().joinToString(" ") },
        fontSize = size.sp, lineHeight = (size * 1.35).sp, letterSpacing = 0.5.sp, color = p.text,
        style = androidx.compose.ui.text.TextStyle(fontFeatureSettings = "tnum"),
    )
}

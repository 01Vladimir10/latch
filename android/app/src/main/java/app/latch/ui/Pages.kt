package app.latch.ui

import android.text.format.DateUtils
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.latch.Account
import app.latch.Details
import app.latch.Found
import app.latch.Host
import app.latch.LatchViewModel
import app.latch.Scan
import app.latch.problem
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// ---- details ----

private val emptyDetails = Details("", "", "", emptyList(), "")

/** Holds the edits of one account and saves them, keeping changes from elsewhere. */
private class Editor(private val model: LatchViewModel, private val id: String) {
    var draft by mutableStateOf(emptyDetails)
    var loaded by mutableStateOf(false)
    var error by mutableStateOf("")
    private var base = emptyDetails

    fun arrive(latest: Details) {
        draft = if (loaded) draft.rebase(base, latest) else latest
        base = latest
        loaded = true
    }

    fun save() {
        if (!loaded || draft == base) return
        val (from, to) = base to draft
        base = to
        model.save(id, from, to) { problem ->
            error = problem?.message.orEmpty()
            if (problem != null && base == to) base = from // not saved, so try again with the next edit
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun DetailsPage(model: LatchViewModel, id: String, onBack: () -> Unit) {
    val account = model.accounts.find { it.id == id && it.deletedAt == 0L }
    if (account == null) { // removed here or on another device
        LaunchedEffect(Unit) { onBack() }
        return
    }
    val p = LocalPalette.current
    val now = rememberNow()
    val editor = remember(id) { Editor(model, id) }
    val draft = editor.draft
    LaunchedEffect(account) { runCatching { editor.arrive(model.details(account)) }.onFailure { if (it is CancellationException) throw it } }
    LaunchedEffect(draft) {
        delay(800)
        editor.save()
    }
    DisposableEffect(id) { onDispose { editor.save() } }
    var tag by remember { mutableStateOf("") }
    fun addTag() {
        val t = tag.trim()
        if (t.isNotEmpty() && draft.tags.none { it.equals(t, true) }) editor.draft = draft.copy(tags = draft.tags + t)
        tag = ""
    }

    Page(account.title, onBack, actions = {
        IconButton(if (account.favorite) Icons.StarFilled else Icons.Star, if (account.favorite) "Remove from favorites" else "Add to favorites", tint = if (account.favorite) p.star else p.text3) { model.favorite(account) }
        IconButton(Icons.Trash2, "Move to trash") { model.trash(account) }
    }) {
        val code = model.codes[id]
        Row(
            Modifier.padding(top = 8.dp, bottom = 24.dp).fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(p.field)
                .clickable(onClickLabel = "Copy code") { model.copy(account) }.padding(16.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            AccountIcon(account, 44.dp)
            Column(Modifier.weight(1f).padding(horizontal = 16.dp)) { CodeText(code, 30) }
            if (account.counter) IconButton(Icons.RefreshCw, "Next code") { model.next(account) }
            else if (code != null) Countdown(now, code.validUntil, account.period, 24.dp)
        }
        if (!editor.loaded) return@Page
        Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
            if (editor.error.isNotEmpty()) ErrorText(editor.error)
            Field(draft.issuer, { editor.draft = draft.copy(issuer = it) }, "Service")
            Field(draft.account, { editor.draft = draft.copy(account = it) }, "Account")
            Column {
                Field(
                    tag, { if (it.endsWith(",")) addTag() else tag = it }, "Tags", placeholder = "Add a tag",
                    options = KeyboardOptions(imeAction = ImeAction.Done), actions = KeyboardActions(onDone = { addTag() }),
                    end = { if (tag.isNotBlank()) IconButton(Icons.Plus, "Add tag") { addTag() } },
                )
                if (draft.tags.isNotEmpty()) FlowRow(Modifier.padding(top = 10.dp), Arrangement.spacedBy(8.dp), Arrangement.spacedBy(8.dp)) {
                    draft.tags.forEach { t ->
                        val (bg, fg) = p.tag(t)
                        Row(
                            Modifier.clip(RoundedCornerShape(6.dp)).background(bg)
                                .clickable(onClickLabel = "Remove tag $t") { editor.draft = draft.copy(tags = draft.tags - t) }.padding(horizontal = 10.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(t, color = fg, fontSize = 14.sp)
                            Icon(Icons.X, "Remove", Modifier.padding(start = 6.dp).size(14.dp), tint = fg)
                        }
                    }
                }
            }
            Field(draft.notes, { editor.draft = draft.copy(notes = it) }, "Notes", placeholder = "Recovery codes, hints…", singleLine = false, minLines = 4)
            Text(if (model.sync.on) "Saved automatically and synced to your other devices." else "Saved automatically.", color = p.text3, fontSize = 13.sp)
        }
    }
}

// ---- adding ----

private enum class Way { Choose, Scan, Key }

@Composable
fun AddPage(model: LatchViewModel, onBack: () -> Unit) {
    var way by remember { mutableStateOf(Way.Choose) }
    var result by remember { mutableStateOf<Scan?>(null) }
    val scope = rememberCoroutineScope()
    DisposableEffect(Unit) { onDispose { model.discardScanned() } }
    val scan = result
    when {
        scan != null && scan.complete -> ChooseScanned(model, scan, onBack)
        way == Way.Scan -> {
            var note by remember { mutableStateOf<String?>(null) }
            var reading by remember { mutableStateOf(false) }
            Scanner(
                "Scan a QR code",
                note ?: if (scan != null) "Scanned ${scan.batchGot} of ${scan.batchSize}. Now show the next code." else "From a website’s two-factor page or an authenticator’s export.",
                onBack = { way = Way.Choose },
            ) { texts ->
                if (texts.any { it.startsWith("LATCH-PAIR") }) return@Scanner "That code connects a phone. This one is already connected"
                if (!reading) {
                    reading = true
                    scope.launch {
                        try {
                            val s = model.scanned(texts)
                            note = null
                            val only = s.accounts.singleOrNull()
                            if (s.complete && only != null && !only.duplicate) model.addScanned(listOf(only), onBack) else result = s
                        } catch (e: Exception) {
                            if (e is CancellationException) throw e
                            note = e.problem().message
                        } finally {
                            reading = false
                        }
                    }
                }
                null
            }
        }
        way == Way.Key -> KeyPage(model, { way = Way.Choose }, onBack)
        else -> Page("Add account", onBack) {
            Choice(Icons.ScanQrCode, "Scan a QR code", "From a website or another authenticator") { way = Way.Scan }
            Choice(Icons.Keyboard, "Enter a setup key", "If you can’t scan the code") { way = Way.Key }
            if (model.sync.on) Text("New accounts also appear on your other devices.", Modifier.padding(top = 16.dp), color = LocalPalette.current.text3, fontSize = 13.sp)
        }
    }
}

@Composable
fun Choice(icon: ImageVector, title: String, text: String, onClick: () -> Unit) {
    val p = LocalPalette.current
    Row(
        Modifier.padding(top = 10.dp).fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(p.field).clickable(role = Role.Button, onClick = onClick).padding(16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, null, tint = p.text2)
        Column(Modifier.weight(1f).padding(start = 16.dp)) {
            Text(title, fontWeight = FontWeight.Medium)
            Text(text, color = p.text2, fontSize = 14.sp)
        }
        Icon(Icons.ChevronRight, null, Modifier.size(18.dp), tint = p.text3)
    }
}

@Composable
private fun ChooseScanned(model: LatchViewModel, scan: Scan, onBack: () -> Unit) {
    val p = LocalPalette.current
    var chosen by remember(scan) { mutableStateOf(scan.accounts.filter { !it.duplicate }.toSet()) }
    Page("Add accounts", onBack) {
        if (scan.skipped > 0) Muted("${scan.skipped} could not be read and were skipped.", Modifier.padding(bottom = 8.dp))
        scan.accounts.forEach { f ->
            val on = f in chosen
            Row(
                Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
                    .clickable(!f.duplicate, role = Role.Checkbox) { chosen = if (on) chosen - f else chosen + f }.defaultMinSize(minHeight = 56.dp).padding(horizontal = 4.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                AccountIcon(preview(f), 34.dp)
                Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
                    Text(f.title, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    val sub = if (f.duplicate) "Already in Latch" else if (f.issuer.isEmpty()) "" else f.account
                    if (sub.isNotEmpty()) Text(sub, color = p.text2, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                androidx.compose.material3.Checkbox(on, null, enabled = !f.duplicate)
            }
        }
        Spacer(Modifier.height(16.dp))
        Button(
            if (chosen.size == 1) "Add 1 account" else "Add ${chosen.size} accounts", Modifier.fillMaxWidth(), Kind.Primary, enabled = chosen.isNotEmpty(),
        ) { model.addScanned(scan.accounts.filter { it in chosen }, onBack) }
    }
}

private fun preview(f: Found) = Account(f.key, false, f.issuer, f.account, "", emptyList(), false, 30, 0)

@Composable
private fun KeyPage(model: LatchViewModel, onBack: () -> Unit, onDone: () -> Unit) {
    var service by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var key by remember { mutableStateOf("") }
    var error by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    val ready = key.isNotBlank() && (service.isNotBlank() || name.isNotBlank())
    val add = {
        if (ready) scope.launch {
            try {
                model.addKey(service, name, key)
                onDone()
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                error = e.problem().message!!
            }
        }
        Unit
    }
    Page("Enter a setup key", onBack) {
        Column(Modifier.padding(top = 8.dp), Arrangement.spacedBy(16.dp)) {
            Field(service, { service = it }, "Service", placeholder = "GitHub", options = KeyboardOptions(KeyboardCapitalization.Words, imeAction = ImeAction.Next))
            Field(name, { name = it }, "Account", placeholder = "Email or user name (optional)", options = KeyboardOptions(keyboardType = KeyboardType.Email, imeAction = ImeAction.Next))
            Field(
                key, { key = it.take(1000); error = "" }, "Setup key", placeholder = "Letters and numbers from the website",
                options = KeyboardOptions(KeyboardCapitalization.None, false, KeyboardType.Password, ImeAction.Done), actions = KeyboardActions(onDone = { add() }),
                style = TextStyle(fontFamily = FontFamily.Monospace),
            )
            if (error.isNotEmpty()) ErrorText(error)
            Button("Add account", Modifier.fillMaxWidth(), Kind.Primary, enabled = ready, onClick = add)
        }
    }
}

// ---- settings ----

@Composable
fun PasswordPage(model: LatchViewModel, onBack: () -> Unit) {
    DisposableEffect(Unit) { onDispose { model.clearProblem() } }
    Page("Change master password", onBack) {
        Muted("New devices will ask for this one. Your other devices keep the one they have.", Modifier.padding(top = 4.dp, bottom = 16.dp))
        NewPassword(model, "Change") { model.setPassword(it, onBack) }
    }
}

private fun ago(unixSeconds: Long, now: Long): String =
    if (now / 1000 - unixSeconds < 60) "just now"
    else DateUtils.getRelativeTimeSpanString(unixSeconds * 1000, now, DateUtils.MINUTE_IN_MILLIS).toString()

@Composable
fun SettingsPage(model: LatchViewModel, host: Host, onBack: () -> Unit, onPassword: () -> Unit, onTrash: () -> Unit) {
    val p = LocalPalette.current
    val now = rememberNow()
    val sync = model.sync
    var leaving by remember { mutableStateOf(false) }
    var stopping by remember { mutableStateOf(false) }
    DisposableEffect(Unit) { onDispose { model.clearProblem() } }
    Page("Settings", onBack) {
        Section("Sync")
        model.problem?.let { ErrorText(it.message!!, Modifier.padding(bottom = 12.dp)) }
        if (!sync.on) {
            Setting("Sync is off", "Your accounts are only on this phone. If you lose it, they are gone.")
            Button("Continue with Google", kind = Kind.Primary) { model.connectGoogle(host) }
        } else {
            if (sync.signedOut) {
                ErrorText("Sync is paused. ${sync.error}")
                Button("Sign in to Google", Modifier.padding(vertical = 12.dp), Kind.Primary) { model.signIn(host) }
            } else Setting(
                "Google Drive",
                listOf(sync.email, when {
                    model.syncing -> "Syncing…"
                    sync.error.isNotEmpty() -> sync.error + if (sync.passing) ". Latch will try again by itself" else ""
                    sync.lastAt > 0 -> "Synced ${ago(sync.lastAt, now)}"
                    else -> "Not synced yet"
                }).filter { it.isNotEmpty() }.joinToString("\n"),
            ) { IconButton(Icons.RefreshCw, "Sync now") { model.syncNow() } }
            if (sync.newer) Muted("Another device uses a newer version of Latch. Update this app to get its changes.", Modifier.padding(bottom = 12.dp))
            DeviceRow(Icons.Smartphone, sync.device, "This phone")
            sync.devices.forEach { DeviceRow(Icons.Monitor, it.name, "Last change ${ago(it.savedAt, now)}") }
            // A phone that joined uses the master password of the other device.
            if (sync.password) Setting("Master password", "Opens your accounts on a new device", onClick = onPassword) {
                Icon(Icons.ChevronRight, null, Modifier.padding(end = 12.dp).size(18.dp), tint = p.text3)
            }
            Button("Turn off sync…", Modifier.padding(top = 8.dp)) { stopping = true }
        }

        Section("Security")
        Setting("Lock after leaving the app", "Turning off the screen always locks Latch.")
        Row(Modifier.padding(bottom = 12.dp), Arrangement.spacedBy(8.dp)) {
            listOf(0 to "At once", 60 to "1 minute", 300 to "5 minutes").forEach { (s, text) ->
                Button(text, kind = if (model.lockAfter == s) Kind.Primary else Kind.Normal) { model.changeLockAfter(s) }
            }
        }
        Line()
        Setting("Allow screenshots", "Also shows Latch in the list of recent apps.") { Switch(model.screenshots, model::changeScreenshots) }

        Section("Accounts")
        val trashed = model.accounts.count { it.deletedAt != 0L }
        Setting("Trash", if (trashed == 0) "Empty" else if (trashed == 1) "1 account" else "$trashed accounts", onClick = onTrash) {
            Icon(Icons.ChevronRight, null, Modifier.padding(end = 12.dp).size(18.dp), tint = p.text3)
        }
        Line()
        Setting("Remove Latch from this phone", if (sync.on) "Deletes the accounts here. Google Drive and your other devices keep them." else "Deletes all accounts. There is no other copy.")
        Button("Remove from this phone…", kind = Kind.Danger) { leaving = true }
        Text("Latch ${remember { version(model) }}", Modifier.padding(top = 32.dp), color = p.text3, fontSize = 13.sp)
    }
    if (stopping) Ask("Turn off sync?", "Your accounts stay on this phone, but changes no longer reach your other devices.", "Turn off", onNo = { stopping = false }) {
        stopping = false
        model.disconnect()
    }
    if (leaving) Ask(
        "Remove all accounts from this phone?",
        if (!sync.on) "Sync is off, so there is no other copy. You won’t be able to get these codes back."
        else if (sync.error.isEmpty() && sync.lastAt > 0) "They stay in Google Drive and on your other devices. Sign in again to get them back."
        else "The last sync did not work, so changes made on this phone may be lost. Google Drive and your other devices keep what they have.",
        "Remove", onNo = { leaving = false },
    ) {
        leaving = false
        model.leave()
    }
}

private fun version(model: LatchViewModel) =
    model.getApplication<android.app.Application>().run { packageManager.getPackageInfo(packageName, 0).versionName }

@Composable
private fun Section(title: String) =
    Text(title, Modifier.padding(top = 20.dp, bottom = 6.dp), color = LocalPalette.current.text3, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)

@Composable
private fun Setting(title: String, text: String, onClick: (() -> Unit)? = null, end: @Composable () -> Unit = {}) {
    Row(
        Modifier.fillMaxWidth().then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier).padding(vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f).padding(end = 12.dp)) {
            Text(title, fontWeight = FontWeight.Medium)
            Text(text, color = LocalPalette.current.text2, fontSize = 14.sp)
        }
        end()
    }
}

@Composable
private fun DeviceRow(icon: ImageVector, name: String, text: String) {
    val p = LocalPalette.current
    Row(Modifier.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Icon(icon, null, Modifier.size(18.dp), tint = p.text3)
        Text(name, Modifier.weight(1f, fill = false).padding(horizontal = 12.dp), maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(text, color = p.text3, fontSize = 13.sp)
    }
}

@Composable
fun TrashPage(model: LatchViewModel, onBack: () -> Unit) {
    val trashed = model.accounts.filter { it.deletedAt != 0L }.sortedByDescending { it.deletedAt }
    var deleting by remember { mutableStateOf<Account?>(null) }
    Page("Trash", onBack) {
        Muted(if (trashed.isEmpty()) "Nothing here." else "Accounts are deleted for good after 30 days.", Modifier.padding(vertical = 8.dp))
        trashed.forEach { a ->
            Row(Modifier.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                AccountIcon(a, 34.dp)
                Column(Modifier.weight(1f).padding(horizontal = 12.dp)) {
                    Text(a.title, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (a.subtitle.isNotEmpty()) Text(a.subtitle, color = LocalPalette.current.text2, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                IconButton(Icons.RotateCcw, "Restore ${a.title}") { model.restore(a) }
                IconButton(Icons.Trash2, "Delete ${a.title} for good", tint = LocalPalette.current.red) { deleting = a }
            }
        }
    }
    deleting?.let { a ->
        Ask("Delete ${a.title} for good?", "You won’t be able to get codes for it any more" + if (model.sync.on) ", on any device." else ".", "Delete", onNo = { deleting = null }) {
            deleting = null
            model.delete(a)
        }
    }
}

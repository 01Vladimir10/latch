package app.latch

import android.app.Application
import android.app.KeyguardManager
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.os.Build
import android.os.PersistableBundle
import android.os.SystemClock
import android.provider.Settings
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.edit
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import app.latch.core.Core
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONArray
import org.json.JSONObject

enum class Stage { Loading, Welcome, Locked, Open }

/** The app's state and everything the screens can do. Runs on the main thread. */
class LatchViewModel(app: Application) : AndroidViewModel(app) {
    private val phone = (app as LatchApp).phone
    private val google = (app as LatchApp).google
    private val keys = KeyBox(app)
    private val prefs = app.getSharedPreferences("settings", Context.MODE_PRIVATE)

    var stage by mutableStateOf(Stage.Loading)
        private set
    var accounts by mutableStateOf(emptyList<Account>())
        private set
    var codes by mutableStateOf(emptyMap<String, Code>())
        private set
    var sync by mutableStateOf(SyncStatus())
        private set
    var syncing by mutableStateOf(false)
        private set
    /** Something is being done that the user has to wait for. */
    var busy by mutableStateOf("")
        private set
    /** A short note at the bottom of the screen. */
    var note by mutableStateOf<Note?>(null)
        private set
    /** Why the vault did not open or the phone could not be connected. */
    var problem by mutableStateOf<Problem?>(null)
        private set

    /** The Google account that is being connected. */
    var cloud by mutableStateOf<Cloud?>(null)
        private set

    class Note(val text: String, val undo: (() -> Unit)? = null)

    var lockAfter by mutableStateOf(prefs.getInt("lockAfter", 60))
        private set
    var screenshots by mutableStateOf(prefs.getBoolean("screenshots", false) || google.testAddress.isNotEmpty())
        private set

    private val changed = Channel<Unit>(Channel.CONFLATED)
    private var session: Job? = null
    private var hiddenAt = 0L
    private var lockTimer: Job? = null

    init {
        viewModelScope.launch {
            try {
                stage = if (io { phone.exists() }) Stage.Locked else Stage.Welcome
            } catch (e: Exception) {
                fail(e)
                stage = Stage.Locked
            }
        }
    }

    private suspend fun <T> io(block: () -> T): T = withContext(Dispatchers.IO) { block() }

    private fun fail(e: Exception) {
        if (e is CancellationException) throw e
        problem = e.problem()
    }

    // ---- connecting ----

    val hasScreenLock get() = getApplication<Application>().getSystemService(KeyguardManager::class.java).isDeviceSecure

    /** Starts with an empty vault on this phone only. */
    fun startAlone(host: Host) = work("Confirm it’s you…") { if (create(host)) opened() }

    /** Makes a vault that only this phone's owner can open; false if they cancelled. */
    private suspend fun create(host: Host): Boolean {
        if (!hasScreenLock) throw Problem("no-screen-lock", "Set up a screen lock in Android’s settings first. It protects your codes")
        busy = "Confirm it’s you…"
        val cipher = host.authenticate("Protect your codes", io { keys.cipherForSaving() }) ?: return false
        val secret = KeyBox.newSecret()
        try {
            io {
                keys.save(cipher, secret)
                phone.create(secret)
            }
        } catch (e: Exception) {
            io { keys.clear() }
            throw e
        } finally {
            secret.fill(0)
        }
        return true
    }

    /** Lets the user choose a Google account and looks what is there. */
    fun connectGoogle(host: Host) = work("Waiting for Google…") {
        val question = io { google.ask("") }
        if (question != null) google.answered(host.show(question) ?: return@work)
        google.email = ""
        busy = "Looking for your accounts…"
        cloud = parseCloud(io { phone.look() }).also { google.email = it.email }
    }

    fun cancelGoogle() {
        cloud = null
        problem = null
        google.email = sync.email
        viewModelScope.launch { io { phone.forget() } }
    }

    fun joinWithPassword(host: Host, password: String) = connect(host, "Checking your master password…") { phone.usePassword(password) }
    fun joinWithCode(host: Host, code: String) = connect(host, "Checking the code…") { phone.useCode(code) }
    fun startSync(host: Host, password: String) = connect(host, "Turning on sync…") { phone.newPassword(password) }

    /** Turns sync on. [prepare] fails if the user got something wrong. */
    private fun connect(host: Host, what: String, prepare: () -> Unit) = work(what) {
        io(prepare)
        val new = stage == Stage.Welcome
        if (new && !create(host)) return@work
        busy = "Getting your accounts…"
        try {
            io { phone.connect(deviceName()) }
        } catch (e: Exception) {
            if (new) io {
                phone.leave()
                keys.clear()
            }
            throw e
        }
        prefs.edit { putBoolean("synced", true) }
        cloud = null
        if (new) opened() else {
            sync = parseStatus(io { phone.status() })
            google.email = sync.email
            load()
            changed.trySend(Unit)
        }
    }

    /** Checks a new master password while it is typed. */
    fun strength(password: String): Pair<Boolean, String> =
        JSONObject(Core.strength(password)).run { getBoolean("ok") to getString("hint") }

    fun setPassword(password: String, done: () -> Unit) = work("Saving…") {
        io { phone.setPassword(password) }
        sync = parseStatus(io { phone.status() })
        changed.trySend(Unit)
        say("Master password changed")
        done()
    }

    fun disconnect() = work("Turning off sync…") {
        io { phone.disconnect() }
        prefs.edit { putBoolean("synced", false) }
        sync = parseStatus(io { phone.status() })
        google.email = ""
        say("Sync is off")
    }

    /** Whether the accounts exist anywhere else; known while locked, too. */
    val synced get() = prefs.getBoolean("synced", false)

    private fun deviceName(): String =
        Settings.Global.getString(getApplication<Application>().contentResolver, Settings.Global.DEVICE_NAME)
            ?.takeIf { it.isNotBlank() } ?: "${Build.MANUFACTURER} ${Build.MODEL}"

    /** Signs in to Google again. */
    fun signIn(host: Host) = work("") {
        val question = io { google.ask(sync.email) }
        if (question != null) google.answered(host.show(question) ?: return@work)
        changed.trySend(Unit)
    }

    /** Removes everything from this phone. */
    fun leave() = work("Removing…") {
        session?.cancel()
        io {
            phone.leave()
            keys.clear()
        }
        prefs.edit { putBoolean("synced", false) }
        forget(Stage.Welcome)
    }

    private fun work(what: String, block: suspend () -> Unit) {
        if (busy.isNotEmpty()) return
        busy = what
        problem = null
        viewModelScope.launch {
            try {
                block()
            } catch (e: Exception) {
                fail(e)
            } finally {
                busy = ""
            }
        }
    }

    fun clearProblem() { problem = null }

    // ---- locking ----

    private var unlocking = false

    fun unlock(host: Host) {
        if (unlocking || stage != Stage.Locked) return
        unlocking = true
        problem = null
        viewModelScope.launch {
            try {
                val cipher = host.authenticate("Unlock Latch", io { keys.cipherForOpening() }) ?: return@launch
                io {
                    val secret = keys.open(cipher)
                    try {
                        phone.unlock(secret)
                    } finally {
                        secret.fill(0)
                    }
                }
                opened()
            } catch (e: KeyBox.Lost) {
                problem = Problem("lost", e.message!!)
            } catch (e: Exception) {
                fail(e)
            } finally {
                unlocking = false
            }
        }
    }

    private suspend fun opened() {
        load()
        sync = parseStatus(io { phone.status() })
        google.email = sync.email
        stage = Stage.Open
        session?.cancel()
        session = viewModelScope.launch {
            launch { keepCodes() }
            keepInSync()
        }
    }

    fun lock() {
        if (stage != Stage.Open) return
        session?.cancel()
        forget(Stage.Locked)
        viewModelScope.launch(Dispatchers.IO) { phone.lock() }
    }

    private fun forget(next: Stage) {
        stage = next
        accounts = emptyList()
        codes = emptyMap()
        sync = SyncStatus()
        note = null
        cloud = null
        problem = null
        google.email = ""
    }

    fun shown() {
        lockTimer?.cancel()
        // The timer does not run while Android has the app frozen.
        if (hiddenAt != 0L && SystemClock.elapsedRealtime() - hiddenAt >= lockAfter * 1000L && busy.isEmpty()) lock()
        hiddenAt = 0
        if (stage == Stage.Open) changed.trySend(Unit)
    }

    fun hidden() {
        hiddenAt = SystemClock.elapsedRealtime()
        lockTimer = viewModelScope.launch {
            delay(lockAfter * 1000L)
            if (busy.isEmpty()) lock()
        }
    }

    fun changeLockAfter(seconds: Int) {
        lockAfter = seconds
        prefs.edit { putInt("lockAfter", seconds) }
    }

    fun changeScreenshots(allowed: Boolean) {
        screenshots = allowed
        prefs.edit { putBoolean("screenshots", allowed) }
    }

    // ---- keeping up to date ----

    private suspend fun load() {
        accounts = parseAccounts(io { phone.accounts() })
        codes = parseCodes(io { phone.codes() })
    }

    /** Gets new codes the moment any of the current ones ends. */
    private suspend fun keepCodes() {
        while (true) {
            val now = System.currentTimeMillis()
            val next = codes.values.filter { it.validUntil > 0 }.minOfOrNull { it.validUntil }
            if (next != null && next <= now) {
                try {
                    codes = parseCodes(io { phone.codes() })
                } catch (_: Exception) {
                    return // locked meanwhile
                }
            }
            delay(if (next == null || next <= now) 200 else (next - now).coerceIn(20, 1000))
        }
    }

    private suspend fun keepInSync() {
        var failures = 0
        while (true) {
            failures = if (exchange()) 0 else failures + 1
            val pause = if (failures == 0) 5 * 60_000L else minOf(30_000L shl minOf(failures - 1, 5), 15 * 60_000L)
            if (withTimeoutOrNull(pause) { changed.receive() } != null) {
                delay(1500) // more changes often follow
                changed.tryReceive()
            }
        }
    }

    private suspend fun exchange(): Boolean {
        syncing = true
        try {
            val status = parseStatus(io { phone.sync() })
            if (stage != Stage.Open) return true
            if (cloud == null) sync = status
            if (cloud == null && status.email.isNotEmpty()) google.email = status.email
            if (status.changed) load()
            return status.error.isEmpty()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            return false // locked meanwhile
        } finally {
            syncing = false
        }
    }

    fun syncNow() { if (!syncing) changed.trySend(Unit) }

    // ---- accounts ----

    private fun change(block: () -> Unit) = viewModelScope.launch {
        try {
            io(block)
            load()
            changed.trySend(Unit)
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            say(e.problem().message!!)
        }
    }

    fun say(text: String, undo: (() -> Unit)? = null) { note = Note(text, undo) }
    fun noteShown(shown: Note) { if (note === shown) note = null }

    fun copy(account: Account) {
        val code = codes[account.id] ?: return
        val clip = ClipData.newPlainText("Code", code.code)
        // Keeps the code out of the preview that Android shows.
        clip.description.extras = PersistableBundle().apply { putBoolean("android.content.extra.IS_SENSITIVE", true) }
        getApplication<Application>().getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
        say("${account.title} code copied")
    }

    fun favorite(account: Account) = change { phone.setFavorite(account.id, !account.favorite) }
    fun next(account: Account) = change { phone.nextCode(account.id) }
    fun restore(account: Account) = change { phone.restore(account.id) }
    fun delete(account: Account) = change { phone.delete(account.id) }
    fun trash(account: Account) {
        change { phone.trash(account.id) }
        say("${account.title} moved to the trash") { restore(account) }
    }

    suspend fun details(account: Account) =
        Details(account.issuer, account.account, account.icon, account.tags, io { phone.notes(account.id) })

    /** Saves in the background, also when the screen is being closed. */
    fun save(id: String, base: Details, next: Details, done: (Problem?) -> Unit = {}) {
        viewModelScope.launch {
            try {
                io { phone.saveDetails(id, base.json(), next.json()) }
                done(null)
                load()
                changed.trySend(Unit)
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                done(e.problem())
            }
        }
    }

    // ---- adding ----

    suspend fun scanned(texts: List<String>): Scan = parseScan(io { phone.scanned(JSONArray(texts).toString()) })
    fun discardScanned() { viewModelScope.launch { io { phone.discardScanned() } } }

    fun addScanned(found: List<Found>, done: () -> Unit) = viewModelScope.launch {
        try {
            io { phone.addScanned(JSONArray(found.map { it.key }).toString()) }
            load()
            changed.trySend(Unit)
            say(if (found.size == 1) "${found[0].title} added" else "${found.size} accounts added")
            done()
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            say(e.problem().message!!)
        }
    }

    suspend fun addKey(issuer: String, name: String, key: String) {
        try {
            io { phone.addKey(issuer, name, key) }
        } catch (e: Exception) {
            throw e.problem()
        }
        load()
        changed.trySend(Unit)
        say("${issuer.ifBlank { name }} added")
    }
}

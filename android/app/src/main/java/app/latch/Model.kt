package app.latch

import java.text.Normalizer
import org.json.JSONArray
import org.json.JSONObject

/** An error to show. The core sends them as "code|message". */
class Problem(val code: String, message: String) : Exception(message)

fun Throwable.problem(): Problem {
    if (this is Problem) return this
    val text = message.orEmpty()
    val code = text.substringBefore('|', "")
    return when {
        code.isNotEmpty() -> Problem(code, text.substringAfter('|'))
        text == "offline" -> Problem("offline", "Google could not be reached. Check your internet connection")
        text == "signed-out" -> Problem("signed-out", "Google no longer accepts this sign-in")
        else -> Problem("error", text.ifEmpty { "Something went wrong (${javaClass.simpleName})" })
    }
}

data class Account(
    val id: String,
    val counter: Boolean,
    val issuer: String,
    val account: String,
    val icon: String,
    val tags: List<String>,
    val favorite: Boolean,
    val period: Int,
    val deletedAt: Long,
) {
    val title get() = issuer.ifEmpty { account }
    val subtitle get() = if (issuer.isEmpty()) "" else account
}

data class Code(val code: String, val validUntil: Long) {
    /** 123456 → "123 456", 12345678 → "1234 5678" */
    val spaced get() = code.take(code.length / 2) + " " + code.drop(code.length / 2)
}

data class Details(val issuer: String, val account: String, val icon: String, val tags: List<String>, val notes: String) {
    fun json() = JSONObject()
        .put("issuer", issuer).put("account", account).put("icon", icon)
        .put("tags", JSONArray(tags)).put("notes", notes).toString()

    /** Takes over changes made elsewhere, except where the user is editing. */
    fun rebase(base: Details, latest: Details) = Details(
        if (issuer == base.issuer) latest.issuer else issuer,
        if (account == base.account) latest.account else account,
        if (icon == base.icon) latest.icon else icon,
        if (tags == base.tags) latest.tags else tags,
        if (notes == base.notes) latest.notes else notes,
    )
}

data class Device(val id: String, val name: String, val savedAt: Long)

/** What is in a Google account. */
data class Cloud(val email: String, val hasData: Boolean, val password: Boolean)

fun parseCloud(text: String) = JSONObject(text).run { Cloud(getString("email"), getBoolean("hasData"), getBoolean("password")) }

data class SyncStatus(
    val on: Boolean = false,
    val password: Boolean = false,
    val email: String = "",
    val device: String = "",
    val lastAt: Long = 0,
    val error: String = "",
    val signedOut: Boolean = false,
    val passing: Boolean = false,
    val changed: Boolean = false,
    val devices: List<Device> = emptyList(),
    val newer: Boolean = false,
)

data class Found(val key: String, val issuer: String, val account: String, val duplicate: Boolean) {
    val title get() = issuer.ifEmpty { account }.ifEmpty { "Unnamed account" }
}

data class Scan(val accounts: List<Found>, val skipped: Int, val batchGot: Int, val batchSize: Int) {
    val complete get() = batchSize <= 1 || batchGot >= batchSize
}

private fun <T> JSONArray.map(f: (JSONObject) -> T) = List(length()) { f(getJSONObject(it)) }
private fun JSONArray.strings() = List(length()) { getString(it) }

fun parseAccounts(text: String) = JSONArray(text).map {
    Account(
        it.getString("id"), it.getBoolean("counter"), it.getString("issuer"), it.getString("account"), it.getString("icon"),
        it.getJSONArray("tags").strings(), it.getBoolean("favorite"), it.getInt("period"), it.getLong("deletedAt"),
    )
}

fun parseCodes(text: String): Map<String, Code> = JSONObject(text).let { o ->
    o.keys().asSequence().associateWith { id -> o.getJSONObject(id).run { Code(getString("code"), getLong("validUntil")) } }
}

fun parseStatus(text: String) = JSONObject(text).run {
    SyncStatus(
        getBoolean("on"), getBoolean("password"),
        getString("email"), getString("device"), getLong("lastAt"), getString("error"), getBoolean("signedOut"),
        getBoolean("passing"), getBoolean("changed"),
        getJSONArray("devices").map { Device(it.getString("id"), it.getString("name"), it.getLong("savedAt")) },
        getBoolean("newer"),
    )
}

fun parseScan(text: String) = JSONObject(text).run {
    Scan(
        getJSONArray("accounts").map { Found(it.getString("key"), it.getString("issuer"), it.getString("account"), it.getBoolean("duplicate")) },
        getInt("skipped"), getInt("batchGot"), getInt("batchSize"),
    )
}

fun parseTexts(text: String) = JSONArray(text).strings()

private val marks = Regex("\\p{M}")
private fun fold(s: String) = Normalizer.normalize(s, Normalizer.Form.NFD).replace(marks, "").lowercase()

/** Every word must match somewhere; matches at the start of the name go first. */
fun search(accounts: List<Account>, query: String): List<Account> {
    val words = fold(query).split(' ').filter { it.isNotEmpty() }
    if (words.isEmpty()) return accounts
    return accounts
        .filter { a -> fold((listOf(a.issuer, a.account) + a.tags).joinToString(" ")).let { t -> words.all { it in t } } }
        .sortedBy { if (fold(it.title).startsWith(words[0])) 0 else 1 }
}

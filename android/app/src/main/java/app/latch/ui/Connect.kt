package app.latch.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import app.latch.Cloud
import app.latch.Host
import app.latch.LatchViewModel

private enum class Step { Password, Code, Words, Scan, New }

/** What follows signing in to Google: opening the accounts that are there, or starting. */
@Composable
fun ConnectPage(model: LatchViewModel, host: Host, cloud: Cloud) {
    val start = if (!cloud.hasData) Step.New else if (cloud.password) Step.Password else Step.Code
    var step by remember { mutableStateOf(start) }
    val go = { next: Step ->
        model.clearProblem()
        step = next
    }
    val back = {
        when (step) {
            start -> model.cancelGoogle()
            Step.Code -> go(start)
            Step.New -> go(Step.Code)
            else -> go(Step.Code)
        }
    }
    BackHandler { back() }
    val problem = model.problem?.message
    when (step) {
        Step.Password -> Page("Welcome back", back) {
            Who(cloud)
            var password by remember { mutableStateOf("") }
            val done = { if (password.isNotEmpty()) model.joinWithPassword(host, password) }
            PasswordField(password, { password = it; model.clearProblem() }, "Master password", new = false, done)
            Muted("The one that opens Latch on your other device.", Modifier.padding(top = 8.dp, bottom = 20.dp))
            if (problem != null) ErrorText(problem, Modifier.padding(bottom = 16.dp))
            Button("Get my accounts", Modifier.fillMaxWidth(), Kind.Primary, enabled = password.isNotEmpty()) { done() }
            Spacer(Modifier.height(8.dp))
            Button("Open them another way", Modifier.fillMaxWidth(), Kind.Quiet) { go(Step.Code) }
        }
        Step.Code -> Page("Open your accounts", back) {
            Who(cloud)
            if (!cloud.password) Muted(
                "To use your master password here, update Latch on your other device, unlock it once and sign in here again. Or choose one of these:",
                Modifier.padding(bottom = 8.dp),
            )
            if (problem != null) ErrorText(problem, Modifier.padding(vertical = 8.dp))
            Choice(Icons.ScanQrCode, "Scan a QR code", "In Latch on your PC: Settings → Sync → Add a phone") { go(Step.Scan) }
            Choice(Icons.Keyboard, "Enter the recovery code", "The 24 words you saved") { go(Step.Words) }
            Choice(Icons.Plus, "Start again", "If you have none of these. The old accounts stay locked") { go(Step.New) }
        }
        Step.Scan -> Scanner("Scan the code on your PC", "In Latch on your PC: Settings → Sync → Add a phone", back) { texts ->
            val code = texts.firstOrNull { it.startsWith("LATCH-PAIR") }
            if (code == null) "That isn’t a Latch pairing code"
            else {
                go(Step.Code)
                model.joinWithCode(host, code)
                null
            }
        }
        Step.Words -> Page("Recovery code", back) {
            var text by remember { mutableStateOf("") }
            val count = remember(text) { Regex("[A-Za-z]+").findAll(text).count() }
            Muted("Paste or type the 24 words. When typing, the first four letters of each are enough.", Modifier.padding(top = 4.dp, bottom = 16.dp))
            Field(
                text, { text = it.take(2000); model.clearProblem() }, "24 words", singleLine = false, minLines = 5,
                // Password keyboards do not learn what is typed.
                options = KeyboardOptions(KeyboardCapitalization.None, false, KeyboardType.Password),
            )
            Muted("$count of 24 words", Modifier.padding(top = 8.dp, bottom = 20.dp))
            if (problem != null) ErrorText(problem, Modifier.padding(bottom = 16.dp))
            Button("Get my accounts", Modifier.fillMaxWidth(), Kind.Primary, enabled = count == 24) { model.joinWithCode(host, text) }
        }
        Step.New -> Page("Choose a master password", back) {
            Who(cloud)
            Muted("You’ll type it once on each new device to open your accounts there. On this phone you use your fingerprint or screen lock.", Modifier.padding(bottom = 16.dp))
            NewPassword(model, "Turn on sync") { model.startSync(host, it) }
        }
    }
}

@Composable
private fun Who(cloud: Cloud) = Muted(cloud.email, Modifier.padding(top = 4.dp, bottom = 16.dp))

/** Asks for a new master password, twice. */
@Composable
fun NewPassword(model: LatchViewModel, action: String, onDone: (String) -> Unit) {
    val p = LocalPalette.current
    var password by remember { mutableStateOf("") }
    var again by remember { mutableStateOf("") }
    val (ok, hint) = remember(password) { if (password.isEmpty()) false to "" else model.strength(password) }
    val same = password == again
    val done = { if (ok && same) onDone(password) }
    PasswordField(password, { password = it; model.clearProblem() }, "Master password", new = true)
    Text(hint, Modifier.padding(top = 6.dp, bottom = 10.dp), color = if (ok) p.text2 else p.red, fontSize = 13.sp)
    PasswordField(again, { again = it }, "Repeat it", new = true, done)
    Text(if (again.isNotEmpty() && !same) "They don’t match yet" else "", Modifier.padding(top = 6.dp, bottom = 10.dp), color = p.red, fontSize = 13.sp)
    Muted("Write it down. Nobody can reset it.", Modifier.padding(bottom = 20.dp))
    model.problem?.message?.let { ErrorText(it, Modifier.padding(bottom = 16.dp)) }
    Button(action, Modifier.fillMaxWidth(), Kind.Primary, enabled = ok && same) { done() }
}

@Composable
private fun PasswordField(value: String, onChange: (String) -> Unit, label: String, new: Boolean, onDone: (() -> Unit)? = null) {
    var visible by remember { mutableStateOf(false) }
    Field(
        value, { onChange(it.take(1024)) }, label, content = if (new) ContentType.NewPassword else ContentType.Password,
        options = KeyboardOptions(KeyboardCapitalization.None, false, KeyboardType.Password, if (onDone != null) ImeAction.Done else ImeAction.Next),
        actions = KeyboardActions(onDone = { onDone?.invoke() }),
        transform = if (visible) VisualTransformation.None else PasswordVisualTransformation(),
        end = { if (value.isNotEmpty()) Button(if (visible) "Hide" else "Show", kind = Kind.Quiet) { visible = !visible } },
    )
}

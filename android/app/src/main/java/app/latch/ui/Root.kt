package app.latch.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import app.latch.Host
import app.latch.LatchViewModel
import app.latch.Stage
import app.latch.R
import kotlinx.coroutines.delay

@Composable
fun Root(model: LatchViewModel, host: Host) {
    val p = LocalPalette.current
    Box(Modifier.fillMaxSize().background(p.bg)) {
        val covered = model.cloud != null || model.busy.isNotEmpty()
        Crossfade(model.stage, if (covered) Modifier.clearAndSetSemantics {} else Modifier, animationSpec = tween(180), label = "stage") { stage ->
            when (stage) {
                Stage.Loading -> Box(Modifier.fillMaxSize())
                Stage.Welcome -> Welcome(model, host)
                Stage.Locked -> Locked(model, host)
                Stage.Open -> Workspace(model, host)
            }
        }
        model.cloud?.let { Cover { ConnectPage(model, host, it) } }
        if (model.busy.isNotEmpty()) Cover {
            BackHandler {}
            Column(Modifier.fillMaxSize(), Arrangement.Center, Alignment.CenterHorizontally) {
                Spinner()
                Muted(model.busy, Modifier.padding(top = 16.dp).semantics { liveRegion = LiveRegionMode.Polite })
            }
        }
        NoteBar(model, Modifier.align(Alignment.BottomCenter))
    }
}

@Composable
private fun NoteBar(model: LatchViewModel, modifier: Modifier) {
    val note = model.note
    var last by remember { mutableStateOf(note) }
    if (note != null) last = note
    LaunchedEffect(note) {
        if (note != null) {
            delay(if (note.undo != null) 5000 else 2200)
            model.noteShown(note)
        }
    }
    AnimatedVisibility(note != null, modifier.safeDrawingPadding(), enter = fadeIn(), exit = fadeOut()) {
        val shown = last ?: return@AnimatedVisibility
        val p = LocalPalette.current
        Row(
            Modifier.padding(start = 20.dp, end = 20.dp, bottom = 84.dp).clip(RoundedCornerShape(10.dp))
                .background(Color(if (p.dark) 0xFF3A3A3A else 0xFF2B2A27))
                .padding(start = 16.dp, end = if (shown.undo != null) 4.dp else 16.dp).semantics { liveRegion = LiveRegionMode.Polite },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(shown.text, Modifier.weight(1f, fill = false).padding(vertical = 13.dp), color = Color.White)
            shown.undo?.let { undo ->
                Button("Undo", kind = Kind.Quiet) {
                    undo()
                    model.noteShown(shown)
                }
            }
        }
    }
}

@Composable
fun Logo(modifier: Modifier = Modifier) {
    Box(modifier.size(72.dp).clip(RoundedCornerShape(18.dp)).background(Color.White), contentAlignment = Alignment.Center) {
        Image(painterResource(R.drawable.ic_launcher_foreground), null, Modifier.requiredSize(136.dp))
    }
}

/** Lies over the page below and keeps touches from it. */
@Composable
private fun Cover(content: @Composable () -> Unit) =
    Box(Modifier.fillMaxSize().background(LocalPalette.current.bg).pointerInput(Unit) { detectTapGestures {} }) { content() }

@Composable
private fun Welcome(model: LatchViewModel, host: Host) {
    Column(
        Modifier.fillMaxSize().safeDrawingPadding().verticalScroll(rememberScrollState()).padding(24.dp),
        Arrangement.Center, Alignment.CenterHorizontally,
    ) {
        Column(Modifier.widthIn(max = 420.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Logo()
            Title("Welcome to Latch", Modifier.padding(top = 24.dp, bottom = 8.dp))
            Muted("Sign in to get the same codes on all your devices. They are encrypted before they leave this phone.", align = TextAlign.Center)
            Spacer(Modifier.height(32.dp))
            model.problem?.let { ErrorText(it.message!!, Modifier.padding(bottom = 16.dp)) }
            Button("Continue with Google", Modifier.fillMaxWidth(), Kind.Primary) { model.connectGoogle(host) }
            Spacer(Modifier.height(8.dp))
            Button("Use only on this phone", Modifier.fillMaxWidth(), Kind.Quiet) { model.startAlone(host) }
        }
    }
}

@Composable
private fun Locked(model: LatchViewModel, host: Host) {
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { if (model.problem == null) model.unlock(host) }
    var asked by remember { mutableStateOf(false) }
    val problem = model.problem
    val lost = problem?.code == "lost" || problem?.code == "corrupt"
    Column(Modifier.fillMaxSize().safeDrawingPadding().padding(24.dp), Arrangement.Center, Alignment.CenterHorizontally) {
        Logo()
        Title("Latch is locked", Modifier.padding(top = 24.dp, bottom = 20.dp))
        if (problem != null) ErrorText(problem.message!!, Modifier.widthIn(max = 420.dp).padding(bottom = 16.dp))
        if (lost) {
            Muted(
                if (model.synced) "Your accounts are still in Google Drive. Start over and sign in to get them back."
                else "Sync was off, so the accounts on this phone can’t be recovered.",
                Modifier.widthIn(max = 420.dp).padding(bottom = 16.dp), TextAlign.Center,
            )
            Button("Start over on this phone", kind = Kind.Primary) { asked = true }
        } else {
            Button("Unlock", Modifier.width(200.dp), Kind.Primary, Icons.Fingerprint) { model.unlock(host) }
        }
    }
    if (asked) Ask(
        "Start over on this phone?", if (model.synced) "Changes made on this phone that were never synced are lost. Your other devices and Google Drive are not affected."
        else "This deletes all accounts on this phone.",
        "Start over", onNo = { asked = false },
    ) {
        asked = false
        model.leave()
    }
}

@Composable
fun Ask(title: String, text: String, yes: String, onNo: () -> Unit, onYes: () -> Unit) {
    val p = LocalPalette.current
    Dialog(onNo) {
        Column(Modifier.clip(RoundedCornerShape(14.dp)).background(p.raised).padding(20.dp)) {
            Text(title, fontSize = 18.sp, fontWeight = FontWeight.SemiBold)
            Muted(text, Modifier.padding(top = 8.dp, bottom = 20.dp))
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp, Alignment.End)) {
                Button("Cancel", onClick = onNo)
                Button(yes, kind = Kind.Danger, onClick = onYes)
            }
        }
    }
}

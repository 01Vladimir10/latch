package app.latch.ui

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.Camera
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.core.resolutionselector.ResolutionSelector
import androidx.camera.core.resolutionselector.ResolutionStrategy
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import app.latch.core.Core
import app.latch.parseTexts
import java.util.concurrent.Executors
import kotlinx.coroutines.delay

/**
 * Reads QR codes with the camera. Pictures are decoded inside the app and never
 * stored. [onFound] returns what to tell the user, or null.
 */
@Composable
fun Scanner(title: String, help: String, onBack: () -> Unit, onFound: (List<String>) -> String?) {
    val context = LocalContext.current
    fun granted() = ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED
    var allowed by remember { mutableStateOf(granted()) }
    var refused by remember { mutableStateOf(false) }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        allowed = it
        refused = !it
    }
    LaunchedEffect(Unit) { if (!allowed) ask.launch(Manifest.permission.CAMERA) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { allowed = granted() }

    if (!allowed) {
        Page(title, onBack) {
            if (refused) {
                Muted("Latch needs the camera to scan the code. Pictures never leave this app.", Modifier.padding(vertical = 16.dp))
                Button("Open Android’s settings", kind = Kind.Primary) {
                    context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null)))
                }
            }
        }
        return
    }

    var message by remember { mutableStateOf("") }
    var camera by remember { mutableStateOf<Camera?>(null) }
    var light by remember { mutableStateOf(false) }
    LaunchedEffect(message) {
        if (message.isNotEmpty()) {
            delay(3000)
            message = ""
        }
    }
    Box(Modifier.fillMaxSize().background(Color.Black)) {
        CameraView(onCamera = { camera = it }, onFail = { message = "The camera could not be started" }) { texts -> onFound(texts)?.let { message = it } }
        Box(Modifier.align(Alignment.Center).size(260.dp).border(3.dp, Color.White.copy(alpha = 0.9f), RoundedCornerShape(24.dp)))
        val backing = Modifier.background(Color.Black.copy(alpha = 0.5f), RoundedCornerShape(24.dp))
        Column(Modifier.fillMaxSize().safeDrawingPadding()) {
            Row(Modifier.fillMaxWidth().padding(6.dp), verticalAlignment = Alignment.CenterVertically) {
                IconButton(Icons.ArrowLeft, "Back", backing, tint = Color.White, onClick = onBack)
                Spacer(Modifier.weight(1f))
                if (camera?.cameraInfo?.hasFlashUnit() == true) IconButton(Icons.Flashlight, if (light) "Light off" else "Light on", backing, tint = Color.White) {
                    light = !light
                    camera?.cameraControl?.enableTorch(light)
                }
            }
            Spacer(Modifier.weight(1f))
            Column(
                Modifier.padding(20.dp).fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(Color.Black.copy(alpha = 0.65f)).padding(16.dp)
                    .semantics { liveRegion = LiveRegionMode.Polite },
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text(title, Modifier.semantics { heading() }, color = Color.White, fontSize = 17.sp, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
                Text(message.ifEmpty { help }, Modifier.padding(top = 4.dp), color = Color.White.copy(alpha = 0.85f), textAlign = TextAlign.Center)
            }
        }
    }
}

@Composable
private fun CameraView(onCamera: (Camera) -> Unit, onFail: () -> Unit, onFound: (List<String>) -> Unit) {
    val context = LocalContext.current
    val owner = LocalLifecycleOwner.current
    val found by rememberUpdatedState(onFound)
    val view = remember { PreviewView(context).apply { implementationMode = PreviewView.ImplementationMode.COMPATIBLE } }
    AndroidView({ view }, Modifier.fillMaxSize())
    DisposableEffect(owner) {
        val main = ContextCompat.getMainExecutor(context)
        val worker = Executors.newSingleThreadExecutor()
        val future = ProcessCameraProvider.getInstance(context)
        var closed = false
        future.addListener({
            if (closed) return@addListener
            try {
                val size = ResolutionSelector.Builder()
                    .setResolutionStrategy(ResolutionStrategy(android.util.Size(1280, 720), ResolutionStrategy.FALLBACK_RULE_CLOSEST_HIGHER_THEN_LOWER))
                    .build()
                val analysis = ImageAnalysis.Builder()
                    .setResolutionSelector(size)
                    .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                    .build()
                analysis.setAnalyzer(worker) { frame ->
                    val texts = frame.use(::read)
                    if (texts.isNotEmpty()) main.execute { if (!closed) found(texts) }
                }
                val preview = Preview.Builder().build().also { it.surfaceProvider = view.surfaceProvider }
                val provider = future.get()
                provider.unbindAll()
                onCamera(provider.bindToLifecycle(owner, CameraSelector.DEFAULT_BACK_CAMERA, preview, analysis))
            } catch (_: Exception) {
                onFail()
            }
        }, main)
        onDispose {
            closed = true
            if (future.isDone) runCatching { future.get().unbindAll() }
            worker.shutdown()
        }
    }
}

private fun read(frame: ImageProxy): List<String> {
    val plane = frame.planes[0] // brightness
    val bytes = ByteArray(plane.buffer.remaining()).also { plane.buffer.get(it) }
    return parseTexts(Core.readFrame(bytes, frame.width.toLong(), frame.height.toLong(), plane.rowStride.toLong()))
}

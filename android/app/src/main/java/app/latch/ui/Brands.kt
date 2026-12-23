package app.latch.ui

import android.content.Context
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.unit.dp
import org.json.JSONArray

class Brand(val color: Color, path: String) {
    val luminance = color.luminance()
    val image by lazy {
        ImageVector.Builder(defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f)
            .addPath(addPathNodes(path), fill = SolidColor(Color.Black))
            .build()
    }
}

/** Finds a logo by whole-word match on the service name, like brands.ts. */
class Brands(context: Context) {
    private val table = JSONArray(context.assets.open("brands.json").bufferedReader().use { it.readText() }).let { list ->
        List(list.length()) { i ->
            val o = list.getJSONObject(i)
            val names = o.getJSONArray("names").let { n -> List(n.length()) { Regex.escape(n.getString(it)) } }
            Regex("(^|[^a-z0-9])(${names.joinToString("|")})([^a-z0-9]|$)", RegexOption.IGNORE_CASE) to
                Brand(Color(o.getString("hex").toLong(16) or 0xFF000000), o.getString("path"))
        }
    }
    private val cache = HashMap<String, Brand?>()

    fun find(name: String): Brand? = cache.getOrPut(name) { table.firstOrNull { it.first.containsMatchIn(name) }?.second }

    companion object {
        @Volatile private var instance: Brands? = null
        fun get(context: Context) = instance ?: synchronized(this) { instance ?: Brands(context.applicationContext).also { instance = it } }
    }
}

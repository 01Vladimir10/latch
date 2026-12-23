package app.latch

import android.app.Application
import app.latch.core.Core
import app.latch.core.Phone
import java.io.File

class LatchApp : Application() {
    lateinit var google: Google
        private set
    lateinit var phone: Phone
        private set

    override fun onCreate() {
        super.onCreate()
        google = Google(this, TestHooks.google(this))
        phone = Core.open(File(filesDir, "vault").path, google.testAddress, google)
    }
}

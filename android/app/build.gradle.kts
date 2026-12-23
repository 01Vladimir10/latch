import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

// Google recognises the app by its name and signing key, so everyone who builds
// Latch needs their own. scripts/build-android.ps1 creates one.
val signing = Properties().apply {
    val file = rootProject.file("signing/signing.properties")
    if (file.exists()) file.inputStream().use { load(it) }
}

android {
    namespace = "app.latch"
    compileSdk = 36

    defaultConfig {
        applicationId = "io.github.x01vladimir10.latch"
        minSdk = 30
        targetSdk = 36
        versionCode = 1
        versionName = "1.0.0"
    }

    signingConfigs {
        if (signing.isNotEmpty()) create("own") {
            storeFile = rootProject.file("signing/latch.jks")
            storePassword = signing.getProperty("password")
            keyAlias = "latch"
            keyPassword = signing.getProperty("password")
        }
    }

    buildTypes {
        val key = signingConfigs.findByName("own") ?: signingConfigs.getByName("debug")
        debug { signingConfig = key }
        release {
            signingConfig = key
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
            ndk { abiFilters += "arm64-v8a" } // phones; emulators run debug builds, which contain everything
        }
    }

    buildFeatures { compose = true }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    packaging { jniLibs { useLegacyPackaging = false } }
    lint { warningsAsErrors = false; abortOnError = true }
}

dependencies {
    implementation(files("libs/core.aar"))
    implementation(platform("androidx.compose:compose-bom:2026.03.01"))
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.12.4")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.10.0")
    implementation("androidx.camera:camera-camera2:1.6.2")
    implementation("androidx.camera:camera-lifecycle:1.6.2")
    implementation("androidx.camera:camera-view:1.6.2")
    implementation("com.google.android.gms:play-services-auth:21.5.1")
}

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "app.tandem"
    compileSdk = 35
    defaultConfig {
        applicationId = "com.malzu.tandem"
        minSdk = 26
        // 34 on purpose: from 37 on, Android asks for one more permission to
        // reach a computer on the local network.
        targetSdk = 34
        versionCode = (System.getenv("TANDEM_BUILD") ?: "1").toInt()
        versionName = "1.3.0"
    }
    // Not signed here: the signing key is private and isn't in this repository.
    buildTypes { release { isMinifyEnabled = false; signingConfig = null } }
    compileOptions { sourceCompatibility = JavaVersion.VERSION_17; targetCompatibility = JavaVersion.VERSION_17 }
    kotlinOptions { jvmTarget = "17" }
    lint { checkReleaseBuilds = false; abortOnError = false }
}

dependencies {
    // Reads the code on the computer without needing the camera permission.
    implementation("com.google.android.gms:play-services-code-scanner:16.1.0")
}

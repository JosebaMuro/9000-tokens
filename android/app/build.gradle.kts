plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val appVersion = (project.findProperty("appVersion") as String?) ?: "1.0.0"
// Versión de Infinito Avatares: la fija avatar.go (avatarVersion).
val avatarVersion = Regex("var avatarVersion = \"([^\"]+)\"")
    .find(rootProject.file("../avatar.go").readText())?.groupValues?.get(1) ?: appVersion
val appCode = (project.findProperty("appCode") as String?)?.toInt() ?: 1

android {
    namespace = "app.infinito.tui"
    compileSdk = 34
    // NDK para libtermux.so: en CI se pasa el que ya trae el runner.
    (project.findProperty("ndkVersion") as String?)?.let { ndkVersion = it }

    defaultConfig {
        applicationId = "app.infinito.tui"
        minSdk = 24
        // 28: Android permite ejecutar Node.js desde la carpeta de la app
        // (igual que hace Termux). Por eso el APK no puede ir a Google Play.
        @Suppress("ExpiredTargetSdkVersion")
        targetSdk = 28
        versionCode = appCode
        versionName = appVersion
        // Solo las arquitecturas para las que va el binario de Infinito.
        ndk { abiFilters += ((project.findProperty("abis") as String?) ?: "arm64-v8a").split(",") }
    }

    buildFeatures { buildConfig = true }

    // Dos apps con el mismo binario: la de siempre (chat, GUI y TUI) y el
    // editor/generador de avatares animados, que se instala aparte.
    flavorDimensions += "app"
    productFlavors {
        create("chat") {
            dimension = "app"
            buildConfigField("boolean", "AVATAR_EDITOR", "false")
            buildConfigField("int", "GUI_PORT", "8686")
            resValue("string", "app_name", "Infinito")
        }
        create("avatares") {
            dimension = "app"
            applicationId = "app.infinito.avatares"
            versionName = avatarVersion
            buildConfigField("boolean", "AVATAR_EDITOR", "true")
            // Otros puertos para poder usarla a la vez que la app principal.
            buildConfigField("int", "GUI_PORT", "8687")
            resValue("string", "app_name", "Infinito Avatares")
        }
    }

    signingConfigs {
        create("release") {
            val ks = System.getenv("ANDROID_KEYSTORE_FILE")
            if (ks != null && file(ks).exists()) {
                storeFile = file(ks)
                storePassword = System.getenv("ANDROID_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("ANDROID_KEY_ALIAS") ?: "infinito"
                keyPassword = System.getenv("ANDROID_KEYSTORE_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            val rel = signingConfigs.getByName("release")
            signingConfig = if (rel.storeFile != null) rel else signingConfigs.getByName("debug")
        }
    }

    // libtermux.so propia, alineada a 16 KB (ver src/main/cpp/CMakeLists.txt).
    externalNativeBuild {
        cmake { path = file("src/main/cpp/CMakeLists.txt") }
    }

    packaging {
        // El binario va como "librería" para poder ejecutarlo; tiene que
        // descomprimirse al instalar.
        jniLibs.useLegacyPackaging = true
        // La libtermux.so del proyecto gana a la de la dependencia (4 KB).
        jniLibs.pickFirsts += "**/libtermux.so"
        // NO QUITAR: libinfinito.so lleva FreeLLMAPI (Node + paquete offline)
        // pegado al final del binario. Con el NDK configurado, Gradle hace
        // "strip" de las .so y borra ese paquete: el APK de la 1.3.0.a y la
        // 1.4.0 salió así (4 MB, sin FreeLLMAPI). scripts/check-apk-pack.py
        // lo comprueba en cada release.
        jniLibs.keepDebugSymbols += "**/libinfinito.so"
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }

    lint {
        abortOnError = false
        checkReleaseBuilds = false
        disable += setOf("ExpiredTargetSdkVersion", "OldTargetApi")
    }
}

dependencies {
    implementation("com.github.termux.termux-app:terminal-view:v0.118.3")
}

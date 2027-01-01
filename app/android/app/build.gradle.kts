plugins {
    id("com.android.application")
    id("dev.flutter.flutter-gradle-plugin")
}

android {
    // The resource namespace can change. Keep the installed application and
    // component names stable for OS updates, widgets, shortcuts and grants.
    namespace = "co.gabber.lifeos"
    compileSdk = 37
    ndkVersion = flutter.ndkVersion
    compileOptions {
 isCoreLibraryDesugaringEnabled=true
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    defaultConfig {
        applicationId = "co.gabber.expenseledger"
        minSdk = 30
        targetSdk = 37
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }
    // Older installed clients must accept the entire signed APK before
    // requesting the incremental index. Compress native libraries on disk.
    packaging {
        jniLibs {
            useLegacyPackaging = true
        }
    }
    signingConfigs {
        create("production") {
            storeFile = System.getenv("LEDGER_KEYSTORE")?.let { file(it) }
            keyAlias = System.getenv("LEDGER_KEY_ALIAS")
            keyPassword = System.getenv("LEDGER_KEY_PASSWORD")
            storePassword = System.getenv("LEDGER_STORE_PASSWORD")
        }
    }
    buildTypes {
        release {
            // CI signs only after the parallel verification lanes have passed.
            if (System.getenv("LIFEOS_DEFER_SIGNING") != "1") {
                signingConfig = signingConfigs.getByName("production")
            }
        }
    }
}
dependencies {
 coreLibraryDesugaring("com.android.tools:desugar_jdk_libs:2.1.5")
 implementation("com.wireguard.android:tunnel:1.0.20260102")
 implementation("com.squareup.okhttp3:okhttp:5.5.1")
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
    implementation("com.google.android.gms:play-services-location:21.3.0")
    implementation("androidx.health.connect:connect-client:1.1.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
    implementation("androidx.core:core:1.18.0")
 // Compile the typed foreground-service check against audio_service’s media API.
 implementation("androidx.media:media:1.7.0")
    implementation("androidx.credentials:credentials:1.5.0")
    implementation("androidx.credentials:credentials-play-services-auth:1.5.0")
}
kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}
flutter {
    source = "../.."
}

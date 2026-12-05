plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "com.clipdav.app"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.clipdav.app"
        minSdk = 26
        targetSdk = 35
        versionCode = 11
        versionName = "1.0.10"

        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    val ksPath = System.getenv("ANDROID_KEYSTORE_PATH")?.trim().orEmpty()
    val ksPass = System.getenv("ANDROID_KEYSTORE_PASSWORD").orEmpty()
    val ksAlias = System.getenv("ANDROID_KEY_ALIAS")?.trim().orEmpty()
    val ksKeyPass = System.getenv("ANDROID_KEY_PASSWORD").orEmpty()
    val hasReleaseSigning = ksPath.isNotEmpty() && ksPass.isNotEmpty() && ksAlias.isNotEmpty()

    signingConfigs {
        if (hasReleaseSigning) {
            create("release") {
                storeFile = file(ksPath)
                storePassword = ksPass
                keyAlias = ksAlias
                keyPassword = ksKeyPass.ifEmpty { ksPass }
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            if (hasReleaseSigning) {
                signingConfig = signingConfigs.getByName("release")
            }
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro"
            )
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    buildFeatures {
        viewBinding = true
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("com.google.android.material:material:1.12.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303")
}

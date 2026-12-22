plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
}

android {
    namespace = "app.ervisio.repo"
    compileSdk = 37
    buildToolsVersion = "37.0.0"

    defaultConfig {
        applicationId = "app.ervisio.repo"
        minSdk = 26
        targetSdk = 37
        versionCode = 2
        versionName = "0.2.0"

        // Where newer APKs are looked for (docs/android.md). A fork sets its own, an empty value turns the check off.
        val updates = providers.gradleProperty("updatesUrl").getOrElse("https://api.github.com/repos/Ervisio/ErvisioRepo/releases?per_page=30")
        buildConfigField("String", "UPDATES_URL", "\"$updates\"")
    }

    // The release key comes from the environment (docs/android.md); without it the release APK is
    // left unsigned, so a local release build still works.
    val releaseKeystore = System.getenv("EREPO_ANDROID_KEYSTORE")?.takeIf { it.isNotBlank() }
    signingConfigs {
        if (releaseKeystore != null) {
            create("release") {
                storeFile = file(releaseKeystore)
                storePassword = System.getenv("EREPO_ANDROID_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("EREPO_ANDROID_KEY_ALIAS")
                keyPassword = System.getenv("EREPO_ANDROID_KEY_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
            if (releaseKeystore != null) signingConfig = signingConfigs.getByName("release")
        }
        debug {
            applicationIdSuffix = ".debug"
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    androidResources {
        generateLocaleConfig = true
    }

    lint {
        warningsAsErrors = false
        checkDependencies = false
    }
}

dependencies {
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.compose.material3)
    implementation(libs.androidx.compose.ui)
    implementation(libs.kotlinx.serialization.json)
}

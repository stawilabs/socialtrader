allprojects {
    repositories {
        google()
        mavenCentral()
    }
}

val newBuildDir: Directory =
    rootProject.layout.buildDirectory
        .dir("../../build")
        .get()
rootProject.layout.buildDirectory.value(newBuildDir)

subprojects {
    val newSubprojectBuildDir: Directory = newBuildDir.dir(project.name)
    project.layout.buildDirectory.value(newSubprojectBuildDir)
}
subprojects {
    project.evaluationDependsOn(":app")
}

// Wallet plugins pulled in by reown_appkit (coinbase_wallet_sdk 1.0.10) declare compileSdk 31,
// which AGP 9 rejects because androidx.annotation-experimental 1.4.0 needs 34 or later, and
// reference a consumer-rules.pro the pub package does not ship. finalizeDsl is the only hook
// AGP 9 still allows to change the DSL after the plugin's own build script has run.
subprojects {
    plugins.withId("com.android.library") {
        extensions.findByType<com.android.build.api.variant.LibraryAndroidComponentsExtension>()
            ?.finalizeDsl { android ->
                val minimum = 36
                if ((android.compileSdk ?: 0) < minimum) android.compileSdk = minimum
                // coinbase_wallet_sdk 1.0.10 lists a consumer-rules.pro that the pub package does not ship.
                android.defaultConfig.consumerProguardFiles.removeIf { !it.exists() }
            }
    }
}

tasks.register<Delete>("clean") {
    delete(rootProject.layout.buildDirectory)
}

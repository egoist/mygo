// The Kotlin of the native module systemcontrols: an Android library, which mygo
// build adds to the app's Gradle build. The build sets its SDK levels, Java
// and Kotlin, and its dependency on MyGo's host library (dev.mygo), which
// brings coroutines: add only what the implementation uses.
plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "com.github.egoist.mygo.plugins.controls.internal.systemcontrols"
}

dependencies {
    implementation("com.google.android.material:material:1.13.0") // the host's version
}

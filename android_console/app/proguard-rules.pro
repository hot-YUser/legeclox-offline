# Keep class and member names intact so UnityPlayerActivity smali -> OfflineBootstrap,
# JNI NativeHook/CoreBridge, and base APK Unity/Firebase/DMM bindings remain 100% ABI-compatible.
-dontobfuscate

# Keep our entire console & bridge package
-keep class com.legeclo.offline.** { *; }

# Keep R$* classes intact so our APK bundler can deterministically remap resource IDs
-keep class **.*R { *; }
-keep class **.*R$* { *; }

# Keep ALL packages that overlap with jp_dmm_x_5.1.0.apk so base Unity/Firebase/DMM code
# binds cleanly to the upgraded single class copies with zero NoSuchMethodError risk.
-keep class _COROUTINE.** { *; }
-keep class android.support.** { *; }
-keep class androidx.activity.** { *; }
-keep class androidx.annotation.** { *; }
-keep class androidx.arch.** { *; }
-keep class androidx.collection.** { *; }
-keep class androidx.concurrent.** { *; }
-keep class androidx.core.** { *; }
-keep class androidx.interpolator.** { *; }
-keep class androidx.lifecycle.** { *; }
-keep class androidx.savedstate.** { *; }
-keep class androidx.startup.** { *; }
-keep class androidx.tracing.** { *; }
-keep class androidx.versionedparcelable.** { *; }
-keep class com.google.common.util.concurrent.** { *; }
-keep class kotlin.** { *; }
-keep class kotlinx.** { *; }
-keep class org.intellij.** { *; }
-keep class org.jetbrains.** { *; }

# Keep Compose JNI graphics path bridge
-keep class androidx.graphics.path.** { *; }
-keep class androidx.profileinstaller.** { *; }
-keep class androidx.emoji2.** { *; }
-keep class androidx.window.** { *; }

# Suppress harmless warnings for optional Android platform/Unity classes resolved at runtime
-dontwarn com.unity3d.**
-dontwarn java.lang.invoke.**
-dontwarn org.codehaus.mojo.animal_sniffer.**

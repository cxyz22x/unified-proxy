# ProGuard rules for UnifiedProxy VPN

# Keep native methods
-keepclasseswithmembernames class * {
    native <methods>;
}

# Keep JNI bridge classes
-keep class com.unifiedproxy.vpn.UnifiedNativeBridge { *; }
-keep class com.unifiedproxy.vpn.V2TunNative { *; }

# Keep VPN service
-keep class com.unifiedproxy.vpn.vpn.V2TunVpnService { *; }
-keep class com.unifiedproxy.vpn.BootReceiver { *; }

# Keep data classes
-keep class com.unifiedproxy.vpn.data.** { *; }
-keep class com.unifiedproxy.vpn.vpn.ProxyConfig { *; }

# Keep Hilt generated classes
-keep class dagger.hilt.** { *; }

# Keep Room entities
-keep class * extends androidx.room.Entity { *; }

# Keep serialization
-keep class kotlinx.serialization.** { *; }
-keep @kotlinx.serialization.Serializable class * { *; }

# Keep Compose
-keep class androidx.compose.** { *; }
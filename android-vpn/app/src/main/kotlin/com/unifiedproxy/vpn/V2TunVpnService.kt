package com.unifiedproxy.vpn

import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import android.util.Log
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.serialization.Serializable

/**
 * V2TunVpnService - Android VPN service that integrates with V2-TUN via JNI
 * Provides system-wide traffic routing through configured proxies
 */
class V2TunVpnService : VpnService() {
    companion object {
        private const val TAG = "V2TunVpnService"
        private const val MTU = 1500
        private const val ADDRESSES = "10.0.0.1/24"
        private const val DNS_SERVERS = "8.8.8.8,1.1.1.1"
        
        @JvmStatic
        var vpnInterface: ParcelFileDescriptor? = null
        @JvmStatic
        var isRunning = false
    }

    override fun onCreate() {
        super.onCreate()
        Log.d(TAG, "V2TunVpnService created")
        // Load native library
        System.loadLibrary("unified_proxy")
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        Log.d(TAG, "Starting V2-TUN VPN service")
        
        if (isRunning) {
            Log.w(TAG, "VPN already running")
            return START_STICKY
        }

        // Prepare VPN builder
        val builder = Builder()
            .setSession("UnifiedProxy V2-TUN")
            .addAddress(ADDRESSES.split("/")[0], ADDRESSES.split("/")[1].toInt())
            .addDnsServer(DNS_SERVERS.split(",")[0])
            .addDnsServer(DNS_SERVERS.split(",")[1])
            .setMtu(MTU)

        // Route all traffic through VPN (0.0.0.0/0)
        builder.addRoute("0.0.0.0", 0)

        // Allow bypass for VPN itself
        builder.addDisallowedApplication(packageName)

        try {
            vpnInterface = builder.establish()
            if (vpnInterface == null) {
                Log.e(TAG, "Failed to establish VPN interface")
                stopSelf()
                return START_NOT_STICKY
            }

            // Get file descriptor
            val fd = vpnInterface!!.fileDescriptor
            
            // Start native V2-TUN
            val result = V2TunNative.setup(
                MTU,
                ADDRESSES,
                DNS_SERVERS,
                "", // allowed apps
                packageName // blocked apps (don't route VPN app)
            )
            Log.d(TAG, "V2-TUN setup: $result")

            isRunning = true
            
            // Start packet processing thread
            startPacketProcessing(fd)
            
        } catch (e: Exception) {
            Log.e(TAG, "Error starting VPN", e)
            stopSelf()
            return START_NOT_STICKY
        }

        return START_STICKY
    }

    private fun startPacketProcessing(fd: java.io.FileDescriptor) {
        Thread {
            // Native V2-TUN handles packet processing
            // This thread just keeps the service alive
            while (isRunning && !Thread.currentThread().isInterrupted) {
                try {
                    Thread.sleep(1000)
                    // Periodic stats logging
                    val stats = V2TunNative.getStats()
                    Log.d(TAG, "V2-TUN Stats: $stats")
                } catch (e: InterruptedException) {
                    break
                }
            }
        }.start()
    }

    override fun onRevoke() {
        Log.d(TAG, "VPN revoked")
        stopVpn()
        super.onRevoke()
    }

    override fun onDestroy() {
        Log.d(TAG, "V2TunVpnService destroyed")
        stopVpn()
        super.onDestroy()
    }

    private fun stopVpn() {
        isRunning = false
        
        V2TunNative.stop()
        
        vpnInterface?.close()
        vpnInterface = null
    }

    fun configureProxy(proxyJson: String): Boolean {
        val result = V2TunNative.configureProxy(proxyJson)
        Log.d(TAG, "Configure proxy result: $result")
        return result.contains("success")
    }
}

/**
 * JNI Native Interface for V2-TUN
 */
object V2TunNative {
    @JvmStatic
    external fun setup(mtu: Int, addresses: String, dns: String, allowed: String, blocked: String): String
    
    @JvmStatic
    external fun configureProxy(proxyJson: String): String
    
    @JvmStatic
    external fun getStats(): String
    
    @JvmStatic
    external fun stop(): String
    
    @JvmStatic
    external fun freeString(ptr: Long)
}

/**
 * Proxy Configuration Model
 */
@Serializable
data class ProxyConfig(
    val id: String,
    val name: String,
    val host: String,
    val port: Int,
    val type: String, // http, socks5, v2ray, trojan, shadowsocks
    val username: String? = null,
    val password: String? = null,
    val region: String? = null,
    val latency: Int = 0,
    val score: Int = 0
) {
    fun toJson(): String {
        return """{
            "type": "$type",
            "host": "$host",
            "port": $port,
            "username": "${username ?: ""}",
            "password": "${password ?: ""}"
        }""".trimIndent()
    }
}

/**
 * VPN Manager - High-level API for managing VPN and proxies
 */
class VpnManager(private val context: Context) {
    companion object {
        private const val PREFS_NAME = "vpn_settings"
        private const val KEY_AUTO_CONNECT = "auto_connect"
        private const val KEY_SELECTED_PROXY = "selected_proxy"
        private const val KEY_PROXY_LIST = "proxy_list"
    }

    private val prefs = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    fun startVpn(): Boolean {
        val intent = VpnService.prepare(context)
        if (intent != null) {
            // Need user permission - caller should startActivityForResult
            return false
        }
        
        context.startForegroundService(Intent(context, V2TunVpnService::class.java))
        return true
    }

    fun stopVpn() {
        context.stopService(Intent(context, V2TunVpnService::class.java))
    }

    fun setAutoConnect(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_AUTO_CONNECT, enabled).apply()
    }

    fun isAutoConnectEnabled(): Boolean {
        return prefs.getBoolean(KEY_AUTO_CONNECT, false)
    }

    fun saveProxies(proxies: List<ProxyConfig>) {
        val json = proxies.map { it.toJson() }.joinToString(",", "[", "]")
        prefs.edit().putString(KEY_PROXY_LIST, json).apply()
    }

    fun loadProxies(): List<ProxyConfig> {
        val json = prefs.getString(KEY_PROXY_LIST, "[]") ?: "[]"
        // Parse JSON - simplified
        return emptyList() // Would use kotlinx.serialization
    }

    fun setSelectedProxy(proxy: ProxyConfig?) {
        if (proxy != null) {
            prefs.edit().putString(KEY_SELECTED_PROXY, proxy.toJson()).apply()
            // Apply to running VPN
            if (V2TunVpnService.isRunning) {
                V2TunVpnService.vpnInterface?.let {
                    // Configure proxy on native side
                }
            }
        } else {
            prefs.edit().remove(KEY_SELECTED_PROXY).apply()
        }
    }

    fun getSelectedProxy(): ProxyConfig? {
        val json = prefs.getString(KEY_SELECTED_PROXY, null)
        return if (json != null) parseProxyJson(json) else null
    }

    private fun parseProxyJson(json: String): ProxyConfig? {
        // Simplified parsing
        return null
    }
}
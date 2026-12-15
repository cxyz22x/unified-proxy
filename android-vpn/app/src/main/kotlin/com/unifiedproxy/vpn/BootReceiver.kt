package com.unifiedproxy.vpn

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log

class BootReceiver : BroadcastReceiver() {
    companion object {
        private const val TAG = "BootReceiver"
    }
    
    override fun onReceive(context: Context, intent: Intent) {
        Log.d(TAG, "Received boot intent: ${intent.action}")
        
        if (intent.action == Intent.ACTION_BOOT_COMPLETED || 
            intent.action == "android.intent.action.QUICKBOOT_POWERON") {
            
            // Check if auto-connect is enabled
            val prefs = context.getSharedPreferences("unified_proxy_settings", Context.MODE_PRIVATE)
            val autoConnect = prefs.getBoolean("auto_connect", false)
            
            if (autoConnect) {
                Log.d(TAG, "Auto-connect enabled, starting VPN service")
                
                // Start VPN service with a small delay to ensure system is ready
                val serviceIntent = Intent(context, V2TunVpnService::class.java)
                if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.O) {
                    context.startForegroundService(serviceIntent)
                } else {
                    context.startService(serviceIntent)
                }
            }
        }
    }
}
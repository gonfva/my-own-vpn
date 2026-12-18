package com.github.gonfva.myownvpn.vpn

import org.json.JSONArray
import org.json.JSONObject

data class AppConfig(
    val provider: String = "aws",
    val region: String = "us-east-1",
    val instanceType: String = "t3.micro",
    val idleTimeoutEnabled: Boolean = false,
    val idleTimeoutMinutes: Int = 30
) {
    fun toJson(): String = JSONObject().apply {
        put("provider", provider)
        put("region", region)
        put("instance_type", instanceType)
        put("idle_timeout_enabled", idleTimeoutEnabled)
        put("idle_timeout_minutes", idleTimeoutMinutes)
    }.toString()

    companion object {
        fun fromJson(json: String): AppConfig {
            val obj = JSONObject(json)
            return AppConfig(
                provider = obj.optString("provider", "aws"),
                region = obj.optString("region", "us-east-1"),
                instanceType = obj.optString("instance_type", "t3.micro"),
                idleTimeoutEnabled = obj.optBoolean("idle_timeout_enabled", false),
                idleTimeoutMinutes = obj.optInt("idle_timeout_minutes", 30)
            )
        }
    }
}

data class RegionOption(
    val id: String,
    val name: String
) {
    companion object {
        fun listFromJson(json: String): List<RegionOption> {
            val arr = JSONArray(json)
            return List(arr.length()) { i ->
                val obj = arr.getJSONObject(i)
                RegionOption(
                    id = obj.getString("id"),
                    name = obj.getString("name")
                )
            }
        }
    }
}

data class VpnUiState(
    val state: String = "Disconnected",
    val statusMessage: String = "Ready to connect",
    val provider: String = "aws",
    val region: String = "us-east-1",
    val instanceType: String = "t3.micro",
    val serverIp: String = "",
    val formattedTime: String = "00:00:00",
    val formattedCost: String = "$0.0000",
    val hourlyRate: String = "",
    val bytesSent: Long = 0,
    val bytesReceived: Long = 0,
    val hasOrphanedVm: Boolean = false,
    val isCleaningUp: Boolean = false,
    val lastError: String? = null,
    val logs: List<String> = emptyList()
) {
    val isDisconnected: Boolean get() = state == "Disconnected"
    val isConnected: Boolean get() = state == "Connected"
    val isBusy: Boolean
        get() = isCleaningUp || state in setOf("Provisioning", "Connecting", "Disconnecting", "Deprovisioning")
}

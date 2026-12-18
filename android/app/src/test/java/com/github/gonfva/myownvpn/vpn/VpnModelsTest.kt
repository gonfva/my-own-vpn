package com.github.gonfva.myownvpn.vpn

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class VpnModelsTest {

    @Test
    fun appConfigRoundTripJson() {
        val cfg = AppConfig(
            provider = "hetzner",
            region = "fsn1",
            instanceType = "cx22",
            idleTimeoutEnabled = true,
            idleTimeoutMinutes = 45
        )
        val parsed = AppConfig.fromJson(cfg.toJson())
        assertEquals(cfg, parsed)
    }

    @Test
    fun regionOptionsParseFromJson() {
        val json = """[{"id":"us-east-1","name":"us-east-1 (US East)"},{"id":"eu-west-1","name":"eu-west-1 (Europe)"}]"""
        val regions = RegionOption.listFromJson(json)
        assertEquals(2, regions.size)
        assertEquals("us-east-1", regions[0].id)
        assertEquals("eu-west-1 (Europe)", regions[1].name)
    }

    @Test
    fun vpnUiStateHelpers() {
        assertTrue(VpnUiState(state = "Disconnected").isDisconnected)
        assertTrue(VpnUiState(state = "Connected").isConnected)
        assertTrue(VpnUiState(state = "Provisioning").isBusy)
        assertFalse(VpnUiState(state = "Connected").isBusy)
    }
}

package org.thornex.musicparty.controller;

import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.AdminLockRequest;
import org.thornex.musicparty.dto.AdminPlayerActionRequest;
import org.thornex.musicparty.dto.SeekResult;
import org.thornex.musicparty.service.ChatService;
import org.thornex.musicparty.service.MusicPlayerService;
import org.thornex.musicparty.service.PrivateDjService;
import org.thornex.musicparty.service.api.BilibiliMusicApiService;
import org.thornex.musicparty.service.api.NeteaseMusicApiService;
import org.thornex.musicparty.service.stream.LiveStreamService;

import java.util.Map;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

/**
 * 管理员 seek 入口：沿用 X-Admin-Password、密码错误拒绝、与成员入口同一服务逻辑、
 * /api/admin/lock type=SEEK / ALL。
 */
class AdminSeekTest {

    private MusicPlayerService player;
    private AdminController controller;

    @BeforeEach
    void setUp() {
        AppProperties props = new AppProperties();
        props.setAdminPassword("pw");
        player = mock(MusicPlayerService.class);
        controller = new AdminController(
                player,
                mock(ChatService.class),
                props,
                mock(AuthController.class),
                mock(NeteaseMusicApiService.class),
                mock(BilibiliMusicApiService.class),
                mock(LiveStreamService.class),
                mock(PrivateDjService.class));
    }

    @Test
    void wrongPasswordIsRejectedBeforeServiceCall() {
        ResponseEntity<?> response = controller.playerAction("wrong",
                new AdminPlayerActionRequest("SEEK", "playback-1", 1_000L));

        assertEquals(HttpStatus.FORBIDDEN, response.getStatusCode());
        verify(player, never()).adminSeek(any(), any());
    }

    @Test
    void adminSeekDelegatesToSharedServiceLogic() {
        when(player.adminSeek("playback-1", 1_000L)).thenReturn(SeekResult.ok("已调整播放进度"));

        ResponseEntity<?> response = controller.playerAction("pw",
                new AdminPlayerActionRequest("SEEK", "playback-1", 1_000L));

        assertEquals(HttpStatus.OK, response.getStatusCode());
        assertEquals("已调整播放进度", ((Map<?, ?>) response.getBody()).get("message"));
        verify(player).adminSeek("playback-1", 1_000L);
    }

    @Test
    void failedSeekReturnsExplicitBadRequestMessage() {
        when(player.adminSeek("stale", 1_000L))
                .thenReturn(SeekResult.fail("SEEK_STALE_PLAYBACK", "播放已切换，请稍后重试"));

        ResponseEntity<?> response = controller.playerAction("pw",
                new AdminPlayerActionRequest("SEEK", "stale", 1_000L));

        assertEquals(HttpStatus.BAD_REQUEST, response.getStatusCode());
        assertEquals("播放已切换，请稍后重试", ((Map<?, ?>) response.getBody()).get("message"));
    }

    @Test
    void adminPreviousDelegatesToPreviousNavigation() {
        ResponseEntity<?> response = controller.playerAction("pw",
                new AdminPlayerActionRequest("PREVIOUS"));

        assertEquals(HttpStatus.OK, response.getStatusCode());
        verify(player).previous("SYSTEM");
    }

    @Test
    void seekLockTypeIsSupported() {
        ResponseEntity<?> response = controller.setLock("pw", new AdminLockRequest("SEEK", false));

        assertEquals(HttpStatus.OK, response.getStatusCode());
        verify(player).setLock("SEEK", false);
    }

    @Test
    void allLockIncludesSeek() {
        ResponseEntity<?> response = controller.setLock("pw", new AdminLockRequest("ALL", true));

        assertEquals(HttpStatus.OK, response.getStatusCode());
        verify(player).setAllLocks(true);
    }

    @Test
    void requestJsonCarriesPlaybackIdAndPosition() throws Exception {
        AdminPlayerActionRequest request = new ObjectMapper().readValue(
                "{\"action\":\"SEEK\",\"playbackId\":\"playback-1\",\"positionMs\":12345}",
                AdminPlayerActionRequest.class);

        assertEquals("SEEK", request.action());
        assertEquals("playback-1", request.playbackId());
        assertEquals(12_345L, request.positionMs());
    }

    @Test
    void legacyActionOnlyJsonStillDeserializes() throws Exception {
        AdminPlayerActionRequest request = new ObjectMapper().readValue(
                "{\"action\":\"PAUSE\"}", AdminPlayerActionRequest.class);

        assertEquals("PAUSE", request.action());
        assertNull(request.playbackId());
        assertNull(request.positionMs());
    }
}

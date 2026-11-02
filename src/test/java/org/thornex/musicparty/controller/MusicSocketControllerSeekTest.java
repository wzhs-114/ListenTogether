package org.thornex.musicparty.controller;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.messaging.MessageHeaders;
import org.springframework.messaging.simp.SimpMessagingTemplate;
import org.thornex.musicparty.dto.PlayerEvent;
import org.thornex.musicparty.dto.SeekRequest;
import org.thornex.musicparty.dto.SeekResult;
import org.thornex.musicparty.dto.User;
import org.thornex.musicparty.service.ChatService;
import org.thornex.musicparty.service.MusicPlayerService;
import org.thornex.musicparty.service.UserService;

import java.util.Optional;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

/**
 * STOMP seek 入口：失败只回发给调用者 /user/queue/events，绝不向 /topic 广播。
 */
class MusicSocketControllerSeekTest {

    private MusicPlayerService player;
    private UserService userService;
    private SimpMessagingTemplate messagingTemplate;
    private MusicSocketController controller;

    @BeforeEach
    void setUp() {
        player = mock(MusicPlayerService.class);
        userService = mock(UserService.class);
        messagingTemplate = mock(SimpMessagingTemplate.class);
        controller = new MusicSocketController(
                player, userService, messagingTemplate, mock(ChatService.class));
        when(userService.getUser("member"))
                .thenReturn(Optional.of(new User("token-member", "member", "Alice")));
    }

    @Test
    void failureIsSentOnlyToCaller() {
        SeekRequest request = new SeekRequest("playback-1", 1_000L);
        when(player.requestSeek("member", request))
                .thenReturn(SeekResult.fail("SEEK_LOCKED", "管理员已锁定进度调整"));

        controller.seek(request, "member");

        verify(messagingTemplate).convertAndSendToUser(
                eq("member"),
                eq("/queue/events"),
                argThat(payload -> payload instanceof PlayerEvent event
                        && "ERROR".equals(event.type())
                        && "SEEK_FAILED".equals(event.action())
                        && "SEEK_LOCKED".equals(event.payload())
                        && "管理员已锁定进度调整".equals(event.message())),
                any(MessageHeaders.class));
        // 不得广播到全房主题
        verify(messagingTemplate, never()).convertAndSend(eq("/topic/player/events"), any(Object.class));
        verify(messagingTemplate, never()).convertAndSend(eq("/topic/player/state"), any(Object.class));
    }

    @Test
    void successSendsNoErrorToCaller() {
        SeekRequest request = new SeekRequest("playback-1", 1_000L);
        when(player.requestSeek("member", request)).thenReturn(SeekResult.ok("已调整播放进度"));

        controller.seek(request, "member");

        verify(messagingTemplate, never()).convertAndSendToUser(
                anyString(), anyString(), any(Object.class), any(MessageHeaders.class));
    }

    @Test
    void missingPayloadIsRejectedWithCallerFeedback() {
        when(player.requestSeek("member", null))
                .thenReturn(SeekResult.fail("SEEK_INVALID_REQUEST", "缺少播放标识"));

        controller.seek(null, "member");

        verify(player).requestSeek("member", null);
        verify(messagingTemplate).convertAndSendToUser(
                eq("member"), eq("/queue/events"), any(PlayerEvent.class), any(MessageHeaders.class));
    }
}

package org.thornex.musicparty.controller;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.messaging.simp.SimpMessagingTemplate;
import org.thornex.musicparty.dto.User;
import org.thornex.musicparty.service.ChatService;
import org.thornex.musicparty.service.MusicPlayerService;
import org.thornex.musicparty.service.UserService;

import java.util.Optional;

import static org.mockito.Mockito.*;

/**
 * STOMP /app/control/previous：游客拒绝，正式成员交给服务端导航逻辑。
 */
class MusicSocketControllerPreviousTest {

    private MusicPlayerService player;
    private UserService userService;
    private MusicSocketController controller;

    @BeforeEach
    void setUp() {
        player = mock(MusicPlayerService.class);
        userService = mock(UserService.class);
        controller = new MusicSocketController(
                player, userService, mock(SimpMessagingTemplate.class), mock(ChatService.class));
        when(userService.getUser("member"))
                .thenReturn(Optional.of(new User("token-member", "member", "Alice")));
        when(userService.getUser("guest"))
                .thenReturn(Optional.of(new User("token-guest", "guest", "游客")));
    }

    @Test
    void guestIsRejected() {
        controller.previousSong("guest");

        verify(player, never()).previous(anyString());
    }

    @Test
    void memberDelegatesToService() {
        controller.previousSong("member");

        verify(player).previous("member");
    }
}

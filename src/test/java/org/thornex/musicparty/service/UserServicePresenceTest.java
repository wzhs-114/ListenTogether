package org.thornex.musicparty.service;

import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.thornex.musicparty.dto.User;
import org.thornex.musicparty.enums.PlayerAction;
import org.thornex.musicparty.event.SystemMessageEvent;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.FileTime;
import java.util.ArrayList;
import java.util.List;

import static org.junit.jupiter.api.Assertions.*;
import static org.thornex.musicparty.enums.PlayerAction.USER_JOIN;
import static org.thornex.musicparty.enums.PlayerAction.USER_LEAVE;

class UserServicePresenceTest {
    @TempDir Path dir;
    private final List<PlayerAction> events = new ArrayList<>();

    private UserService room() {
        return new UserService(event -> {
            if (event instanceof SystemMessageEvent message) events.add(message.getAction());
        }, dir.resolve("remote-interrupted").toString());
    }

    private void interruption(long at) throws IOException {
        Path marker = Files.writeString(dir.resolve("remote-interrupted"), "1\n");
        Files.setLastModifiedTime(marker, FileTime.fromMillis(at));
    }

    @Test void lateTunnelSignalProtectsBothFriendsAndStaleSessions() throws IOException {
        UserService room = room();
        room.handleConnect("local", "host", "房主");
        room.handleConnect("s1", "a", "甲");
        room.handleConnect("s2", "b", "乙");
        room.disconnectUser("s1");
        long lost = room.disconnectUser("s2").orElseThrow().getLastActiveTime();
        interruption(lost + 1_500);
        assertFalse(room.confirmPendingLeaves(lost + 10_500));
        assertEquals(1, room.getOnlineUserSummaries().size());
        assertEquals(3, room.getRoomMembers().size());
        assertEquals(java.util.Set.of("host"), room.recentlyActiveAt(lost + 10_500));
        assertTrue(room.getUserBySession("s1").isEmpty());
        assertFalse(room.confirmPendingLeaves(lost + 19_000));
        room.handleConnect("s3", "a", "甲");
        assertFalse(room.confirmPendingLeaves(lost + 43_000));
        room.handleConnect("s4", "b", "乙");
        room.handleConnect("s5", "b", "乙");
        assertTrue(room.disconnectUser("s4").isEmpty());
        assertFalse(room.confirmPendingLeaves(lost + 70_000));
        assertEquals(3, room.getOnlineUserSummaries().size());
        assertEquals(3, room.getRoomMembers().size());
        assertTrue(events.isEmpty());
    }

    @Test void repeatedSignalCannotKeepAbsentMemberForever() throws IOException {
        UserService room = room();
        room.handleConnect("s1", "a", "甲");
        interruption(System.currentTimeMillis());
        long lost = room.disconnectUser("s1").orElseThrow().getLastActiveTime();
        assertFalse(room.confirmPendingLeaves(lost + 10_000));
        interruption(lost + 55_000);
        assertFalse(room.confirmPendingLeaves(lost + 64_999));
        assertTrue(room.confirmPendingLeaves(lost + 65_000));
        assertFalse(room.confirmPendingLeaves(lost + 70_000));
        assertTrue(room.getRoomMembers().isEmpty());
        assertEquals(List.of(USER_LEAVE), events);
        room.handleConnect("s2", "a", "甲");
        assertEquals(List.of(USER_LEAVE, USER_JOIN), events);
    }

    @Test void ordinaryLeaveUsesOriginalTimeoutAndGuestStaysSilent() throws IOException {
        interruption(System.currentTimeMillis() - 5_000);
        UserService room = room();
        room.handleConnect("s1", "a", "甲");
        room.handleConnect("s2", "b", "游客");
        User a = room.disconnectUser("s1").orElseThrow();
        User b = room.disconnectUser("s2").orElseThrow();
        assertTrue(room.getRecentlyActiveUserTokens().contains("a"));
        assertFalse(room.getRecentlyActiveUserTokens().contains("b"));
        assertFalse(room.confirmPendingLeaves(a.getLastActiveTime() + 9_999));
        assertTrue(room.confirmPendingLeaves(b.getLastActiveTime() + 10_000));
        assertTrue(room.getRoomMembers().isEmpty());
        assertEquals(List.of(USER_LEAVE), events);
    }
}

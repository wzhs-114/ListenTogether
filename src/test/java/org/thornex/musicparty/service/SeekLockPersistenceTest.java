package org.thornex.musicparty.service;

import com.fasterxml.jackson.databind.DeserializationFeature;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.controller.AuthController;
import org.thornex.musicparty.dto.SettingsSnapshot;
import org.thornex.musicparty.service.api.NeteaseMusicApiService;
import org.thornex.musicparty.service.stream.LiveStreamService;

import java.io.File;
import java.nio.file.Files;
import java.util.List;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

/**
 * seekLocked 持久化兼容：旧数据缺省 true、保存新字段、回填不覆盖用户记录。
 */
class SeekLockPersistenceTest {

    private final ObjectMapper mapper = new ObjectMapper()
            .configure(DeserializationFeature.FAIL_ON_UNKNOWN_PROPERTIES, false);

    private MusicPlayerService realPlayer() {
        return new MusicPlayerService(
                List.of(),
                mock(UserService.class),
                mock(LocalCacheService.class),
                mock(LiveStreamService.class),
                mock(MusicQueueManager.class),
                mock(org.springframework.context.ApplicationEventPublisher.class),
                new AppProperties(),
                mock(NeteaseMusicApiService.class),
                mock(PrivateDjService.class));
    }

    private QueuePersistenceService persistence(AppProperties props, MusicPlayerService player) {
        return new QueuePersistenceService(
                mock(MusicQueueManager.class),
                mock(ChatService.class),
                props,
                mapper,
                player,
                mock(AuthController.class),
                mock(LiveStreamService.class));
    }

    private AppProperties propsFor(File file) {
        AppProperties props = new AppProperties();
        props.getQueue().setPersistenceFile(file.getAbsolutePath());
        return props;
    }

    @Test
    void runtimeDefaultIsLocked() {
        MusicPlayerService player = realPlayer();

        assertTrue(player.getPlayerSettings().seekLocked());
        assertTrue(player.getCurrentPlayerState().isSeekLocked());
    }

    @Test
    void oldSettingsWithoutSeekLockedKeepDefaultLocked() {
        MusicPlayerService player = realPlayer();

        // 旧版 9 参数构造（seekLocked 未持久化）
        player.applyPlayerSettings(new SettingsSnapshot.PlayerSettings(
                "SHUFFLE", true, true, true, 0.75, 20, true, true, true));

        assertTrue(player.getCurrentPlayerState().isSeekLocked(),
                "旧数据缺少 seekLocked 时必须保持默认锁定");
    }

    @Test
    void persistedUnlockedValueIsRestored() {
        MusicPlayerService player = realPlayer();

        player.applyPlayerSettings(new SettingsSnapshot.PlayerSettings(
                null, null, null, null, null, null, null, null, null, false));

        assertFalse(player.getCurrentPlayerState().isSeekLocked());
        assertFalse(player.getPlayerSettings().seekLocked());
    }

    @Test
    void saveWritesSeekLockedField() throws Exception {
        File tmp = File.createTempFile("queue-seek-lock", ".json");
        tmp.deleteOnExit();
        AppProperties props = propsFor(tmp);

        MusicPlayerService player = mock(MusicPlayerService.class);
        when(player.getPlayerSettings()).thenReturn(new SettingsSnapshot.PlayerSettings(
                "SEQUENTIAL", false, false, false, 0.5, 15, false, false, false, false));

        persistence(props, player).saveData();

        JsonNode root = mapper.readTree(Files.readString(tmp.toPath()));
        JsonNode playerNode = root.path("settings").path("player");
        assertTrue(playerNode.has("seekLocked"), "保存文件必须包含 seekLocked");
        assertFalse(playerNode.path("seekLocked").asBoolean());
    }

    @Test
    void loadingOldFileWithoutSeekLockedKeepsRuntimeDefaultTrue() throws Exception {
        File tmp = File.createTempFile("queue-old", ".json");
        tmp.deleteOnExit();
        Files.writeString(tmp.toPath(),
                "{\"queue\":[],\"history\":[],\"chatHistory\":[],"
                + "\"settings\":{\"player\":{\"playMode\":\"SHUFFLE\"}}}");

        MusicPlayerService player = realPlayer();
        persistence(propsFor(tmp), player).loadData();

        assertEquals("SHUFFLE", player.getCurrentPlayerState().playMode());
        assertTrue(player.getCurrentPlayerState().isSeekLocked(),
                "旧持久化文件没有 seekLocked → 默认 true");
    }

    @Test
    void loadingFileWithUnlockedSeekRestoresIt() throws Exception {
        File tmp = File.createTempFile("queue-unlocked", ".json");
        tmp.deleteOnExit();
        Files.writeString(tmp.toPath(),
                "{\"queue\":[],\"history\":[],\"chatHistory\":[],"
                + "\"settings\":{\"player\":{\"seekLocked\":false}}}");

        MusicPlayerService player = realPlayer();
        persistence(propsFor(tmp), player).loadData();

        assertFalse(player.getCurrentPlayerState().isSeekLocked());
    }

    @Test
    void saveThenLoadRoundTripPreservesUnlockedSeek() throws Exception {
        File tmp = File.createTempFile("queue-roundtrip", ".json");
        tmp.deleteOnExit();
        AppProperties props = propsFor(tmp);

        MusicPlayerService source = realPlayer();
        source.applyPlayerSettings(new SettingsSnapshot.PlayerSettings(
                null, null, null, null, null, null, null, null, null, false));
        persistence(props, source).saveData();

        MusicPlayerService target = realPlayer();
        assertTrue(target.getCurrentPlayerState().isSeekLocked());
        persistence(props, target).loadData();

        assertFalse(target.getCurrentPlayerState().isSeekLocked(),
                "保存的 seekLocked=false 必须能恢复");
    }

    @Test
    void oldJsonWithoutSeekLockedDeserializesToNull() throws Exception {
        SettingsSnapshot snapshot = mapper.readValue(
                "{\"player\":{\"playMode\":\"SHUFFLE\"}}", SettingsSnapshot.class);

        assertNull(snapshot.player().seekLocked(), "缺失字段应为 null，由运行时保持默认 true");
    }
}

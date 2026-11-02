package org.thornex.musicparty.controller;

import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.boot.test.context.TestConfiguration;
import org.springframework.boot.test.mock.mockito.MockBean;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Import;
import org.springframework.http.HttpStatus;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.MvcResult;
import org.thornex.musicparty.dto.CoverImage;
import org.thornex.musicparty.dto.LyricsResponse;
import org.thornex.musicparty.dto.Music;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.dto.Playlist;
import org.thornex.musicparty.dto.UserSearchResult;
import org.thornex.musicparty.exception.CoverProxyException;
import org.thornex.musicparty.service.CoverProxyService;
import org.thornex.musicparty.service.api.IMusicApiService;
import reactor.core.publisher.Mono;

import java.util.List;

import static org.mockito.Mockito.when;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.asyncDispatch;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.content;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.request;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

/**
 * 真实 MVC 管道下的接口契约：封面代理字节/错误状态，以及歌词结构化的 instrumental 字段。
 */
@SpringBootTest
@AutoConfigureMockMvc
@Import(ApiControllerHttpTest.FakeLyricsConfig.class)
class ApiControllerHttpTest {

    @Autowired
    private MockMvc mockMvc;

    @MockBean
    private CoverProxyService coverProxyService;

    @Test
    void coverEndpointWritesImageBytes() throws Exception {
        byte[] bytes = new byte[]{1, 2, 3, 4};
        when(coverProxyService.fetchCover("netease", "1"))
                .thenReturn(Mono.just(new CoverImage(bytes, "image/png")));

        mockMvc.perform(get("/api/music/cover/netease/1"))
                .andExpect(status().isOk())
                .andExpect(content().contentType("image/png"))
                .andExpect(content().bytes(bytes));
    }

    @Test
    void coverEndpointMapsUnknownTrackTo404Json() throws Exception {
        when(coverProxyService.fetchCover("netease", "missing"))
                .thenReturn(Mono.error(new CoverProxyException(HttpStatus.NOT_FOUND, "未找到该曲目的封面")));

        mockMvc.perform(get("/api/music/cover/netease/missing"))
                .andExpect(status().isNotFound())
                .andExpect(jsonPath("$.message").value("未找到该曲目的封面"));
    }

    @Test
    void lyricsEndpointExposesInstrumentalFlagOverHttp() throws Exception {
        // Mono 返回值走 Spring MVC 的响应式异步管道，需要 asyncDispatch 后再断言响应体
        MvcResult pending = mockMvc.perform(get("/api/music/lyrics/test/1"))
                .andExpect(request().asyncStarted())
                .andReturn();

        mockMvc.perform(asyncDispatch(pending))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.original").value("lrc-original"))
                .andExpect(jsonPath("$.translated").value("lrc-translated"))
                .andExpect(jsonPath("$.instrumental").value(true));
    }

    @Test
    void legacyLyricEndpointStaysPlainString() throws Exception {
        MvcResult pending = mockMvc.perform(get("/api/music/lyric/test/1"))
                .andExpect(request().asyncStarted())
                .andReturn();

        mockMvc.perform(asyncDispatch(pending))
                .andExpect(status().isOk())
                .andExpect(content().string("legacy-original"));
    }

    /** 仅测试用平台，避免替换真实网易/B站 bean 影响上下文。 */
    @TestConfiguration
    static class FakeLyricsConfig {
        @Bean
        IMusicApiService fakeLyricsApiService() {
            return new IMusicApiService() {
                @Override
                public String getPlatformName() {
                    return "test";
                }

                @Override
                public Mono<List<Music>> searchMusic(String keyword) {
                    return Mono.just(List.of());
                }

                @Override
                public Mono<PlayableMusic> getPlayableMusic(String musicId) {
                    return Mono.empty();
                }

                @Override
                public Mono<List<Playlist>> getUserPlaylists(String userId) {
                    return Mono.just(List.of());
                }

                @Override
                public Mono<List<Music>> getPlaylistMusics(String playlistId, int offset, int limit) {
                    return Mono.just(List.of());
                }

                @Override
                public Mono<List<UserSearchResult>> searchUsers(String keyword) {
                    return Mono.just(List.of());
                }

                @Override
                public Mono<String> getLyric(String musicId) {
                    return Mono.just("legacy-original");
                }

                @Override
                public Mono<LyricsResponse> getLyrics(String musicId) {
                    return Mono.just(new LyricsResponse("lrc-original", "lrc-translated", true));
                }
            };
        }
    }
}

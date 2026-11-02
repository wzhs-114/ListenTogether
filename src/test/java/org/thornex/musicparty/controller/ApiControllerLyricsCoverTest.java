package org.thornex.musicparty.controller;

import org.junit.jupiter.api.Test;
import org.springframework.http.ResponseEntity;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.CoverImage;
import org.thornex.musicparty.dto.LyricsResponse;
import org.thornex.musicparty.service.CoverProxyService;
import org.thornex.musicparty.service.api.IMusicApiService;
import reactor.core.publisher.Mono;

import java.util.List;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

/**
 * 路由层契约：/music/lyrics 返回双轨 JSON，/music/lyric 保持字符串，/music/cover 只按平台+id 取图。
 */
class ApiControllerLyricsCoverTest {

    private ApiController controller(IMusicApiService service, CoverProxyService coverProxy) {
        when(service.getPlatformName()).thenReturn("netease");
        return new ApiController(List.of(service), new AppProperties(), coverProxy);
    }

    @Test
    void lyricsEndpointReturnsDualTrackJsonWithInstrumentalFlag() {
        IMusicApiService service = mock(IMusicApiService.class);
        when(service.getLyrics("1"))
                .thenReturn(Mono.just(new LyricsResponse("original", "translated", true)));

        LyricsResponse response = controller(service, mock(CoverProxyService.class))
                .getLyrics("netease", "1").block();

        assertNotNull(response);
        assertEquals("original", response.original());
        assertEquals("translated", response.translated());
        assertTrue(response.instrumental(), "路由层必须原样透传 instrumental");
    }

    @Test
    void legacyLyricEndpointReturnsString() {
        IMusicApiService service = mock(IMusicApiService.class);
        when(service.getLyric("1")).thenReturn(Mono.just("original"));

        String response = controller(service, mock(CoverProxyService.class))
                .getLyric("netease", "1").block();

        assertEquals("original", response);
    }

    @Test
    void coverEndpointReturnsImageBytesFromProxy() {
        IMusicApiService service = mock(IMusicApiService.class);
        CoverProxyService coverProxy = mock(CoverProxyService.class);
        byte[] bytes = new byte[]{1, 2, 3};
        when(coverProxy.fetchCover("netease", "1"))
                .thenReturn(Mono.just(new CoverImage(bytes, "image/png")));

        ResponseEntity<?> response = controller(service, coverProxy)
                .getCover("netease", "1");

        assertNotNull(response);
        assertEquals(200, response.getStatusCode().value());
        assertEquals("image/png", response.getHeaders().getContentType().toString());
        assertArrayEquals(bytes, (byte[]) response.getBody());
    }

    @Test
    void coverEndpointMapsProxyErrorsToExplicitStatus() {
        IMusicApiService service = mock(IMusicApiService.class);
        CoverProxyService coverProxy = mock(CoverProxyService.class);
        when(coverProxy.fetchCover("netease", "unknown"))
                .thenReturn(Mono.error(new org.thornex.musicparty.exception.CoverProxyException(
                        org.springframework.http.HttpStatus.NOT_FOUND, "未找到该曲目的封面")));

        ResponseEntity<?> response = controller(service, coverProxy)
                .getCover("netease", "unknown");

        assertNotNull(response);
        assertEquals(404, response.getStatusCode().value());
        assertEquals("未找到该曲目的封面",
                ((java.util.Map<?, ?>) response.getBody()).get("message"));
    }
}

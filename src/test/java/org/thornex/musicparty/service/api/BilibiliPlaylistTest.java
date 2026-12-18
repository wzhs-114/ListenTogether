package org.thornex.musicparty.service.api;

import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.web.reactive.function.client.ClientResponse;
import org.springframework.web.reactive.function.client.WebClient;
import org.springframework.web.util.UriComponentsBuilder;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.Music;
import org.thornex.musicparty.exception.ApiRequestException;
import org.thornex.musicparty.service.LocalCacheService;
import reactor.core.publisher.Mono;

import java.util.ArrayList;
import java.util.List;
import java.util.function.IntFunction;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

class BilibiliPlaylistTest {
    private final List<Integer> requestedPages = new ArrayList<>();
    private String lastQuery;

    @Test
    void searchIsScopedToOneFolderAndEncodesUserInput() {
        var api = service(page -> page(1197, 1, false, false));
        assertEquals("BV1197", api.findPlaylistCandidates("42", "回声 & +").block().getFirst().id());
        assertTrue(lastQuery.contains("media_id=42"));
        assertTrue(lastQuery.contains("type=0&keyword=%E5%9B%9E%E5%A3%B0%20%26%20%2B"));
        assertEquals(List.of(1), requestedPages);
        api.getPlaylistPage("42", 20, 20).block();
        assertFalse(lastQuery.contains("keyword"));
    }

    private final ObjectMapper json = new ObjectMapper();

    @Test
    void businessFailureIsAnErrorAndAFullLastPageDoesNotClaimMore() {
        var api = service(page -> page == 1 ? page(1, 20, false, false) : """
                {"code":-412,"message":"request blocked"}
                """);

        var lastPage = api.getPlaylistPage("123", 0, 20).block();
        assertEquals(20, lastPage.songs().size());
        assertFalse(lastPage.hasMore());
        assertThrows(ApiRequestException.class, () -> api.getPlaylistPage("123", 20, 20).block());
    }

    @Test
    void importPaginatesAndSkipsUnavailableVideosWithinTheImportLimit() {
        var api = service(page -> page == 1 ? page(1, 20, true, true) : page(21, 20, true, false));

        var tracks = api.getPlaylistImportTracks("123", 25).block();
        assertEquals(25, tracks.size());
        assertEquals("BV2", tracks.getFirst().id());
        assertEquals("BV26", tracks.getLast().id());
        assertTrue(tracks.stream().map(Music::id).noneMatch("INVALID_SKIP"::equals));
        assertEquals(List.of(1, 2), requestedPages);
    }

    @Test
    void importStopsAtLastPageAndPropagatesASecondPageFailure() {
        var api = service(page -> page(1, 20, false, false));
        assertEquals(20, api.getPlaylistImportTracks("123", 100).block().size());
        assertEquals(List.of(1), requestedPages);
        requestedPages.clear();

        var failingApi = service(page -> page == 1 ? page(1, 20, true, false) : """
                {"code":-404,"message":"folder inaccessible"}
                """);
        assertThrows(ApiRequestException.class, () -> failingApi.getPlaylistImportTracks("123", 100).block());
        assertEquals(List.of(1, 2), requestedPages);
    }

    private String page(int first, int count, boolean hasMore, boolean invalidFirst) {
        var body = json.createObjectNode().put("code", 0);
        var data = body.putObject("data").put("has_more", hasMore);
        var medias = data.putArray("medias");
        for (int index = first; index < first + count; index++) {
            medias.addObject().put("bvid", "BV" + index)
                    .put("duration", 120)
                    .put("title", invalidFirst && index == first ? "已失效视频" : "Video " + index);
        }
        return body.toString();
    }

    private BilibiliMusicApiService service(IntFunction<String> body) {
        AppProperties properties = new AppProperties();
        properties.getBilibili().setBaseUrl("http://localhost");
        var cookies = mock(BilibiliCookieService.class);
        when(cookies.hasCookie()).thenReturn(true);
        when(cookies.getCookieHeader()).thenReturn(Mono.just("fixture"));
        var client = WebClient.builder().exchangeFunction(request -> {
            lastQuery = request.url().getRawQuery();
            var query = UriComponentsBuilder.fromUri(request.url()).build().getQueryParams();
            int page = Integer.parseInt(query.getFirst("pn"));
            requestedPages.add(page);
            return Mono.just(ClientResponse.create(HttpStatus.OK)
                    .header(HttpHeaders.CONTENT_TYPE, MediaType.APPLICATION_JSON_VALUE)
                    .body(body.apply(page)).build());
        }).build();
        return new BilibiliMusicApiService(client, properties, mock(LocalCacheService.class),
                mock(BilibiliWbiService.class), cookies);
    }
}

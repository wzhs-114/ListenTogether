package org.thornex.musicparty.dto;

import java.util.List;

public record PlaylistPage(List<Music> songs, boolean hasMore) {}

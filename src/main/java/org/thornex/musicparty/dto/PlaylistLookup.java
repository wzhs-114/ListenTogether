package org.thornex.musicparty.dto;

import java.util.List;

/** A complete title/artist index, or a shortlist which cannot rule out other matches. */
public record PlaylistLookup(List<Music> songs, boolean complete) {}

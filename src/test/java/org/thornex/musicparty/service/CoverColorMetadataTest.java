package org.thornex.musicparty.service;

import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNull;

/**
 * 封面颜色头的严格校验：只接受 V:0.3 与完整、无重复的 M/T/B/L/R 六位十六进制
 * domain;custom，并规范化为固定键序/大写；其余一律省略。
 */
class CoverColorMetadataTest {

    private static final String VALID =
            "V:0.3|M:32C8A0;32C8A0|T:FFFFFF;F8F8F8|B:102030;A0B0C0|L:112233;445566|R:778899;AABBCC";

    @Test
    void validCanonicalValueIsKept() {
        assertEquals(VALID, CoverColorMetadata.normalize(VALID));
    }

    @Test
    void keysAndHexAreNormalizedToCanonicalForm() {
        String shuffled = "r:778899;aabbcc|v:0.3|l:112233;445566|m:32c8a0;32c8a0"
                + "|b:102030;a0b0c0|t:ffffff;f8f8f8";
        assertEquals(VALID, CoverColorMetadata.normalize(shuffled));
    }

    @Test
    void missingEmptyOrOversizedValueIsRejected() {
        assertNull(CoverColorMetadata.normalize(null));
        assertNull(CoverColorMetadata.normalize(""));
        assertNull(CoverColorMetadata.normalize("V:0.3"));
        assertNull(CoverColorMetadata.normalize(VALID + "|S:000000;000000"));
        assertNull(CoverColorMetadata.normalize("V:0.3|M:" + "A".repeat(600) + "|T:FFFFFF;F8F8F8"
                + "|B:102030;A0B0C0|L:112233;445566|R:778899;AABBCC"));
    }

    @Test
    void duplicateUnknownOrIncompleteKeysAreRejected() {
        // 六段但 M 重复、缺少 T。
        assertNull(CoverColorMetadata.normalize(
                "V:0.3|M:32C8A0;32C8A0|M:32C8A0;32C8A0|B:102030;A0B0C0|L:112233;445566|R:778899;AABBCC"));
        // 缺少 R。
        assertNull(CoverColorMetadata.normalize(
                "V:0.3|M:32C8A0;32C8A0|T:FFFFFF;F8F8F8|B:102030;A0B0C0|L:112233;445566"));
        // 六段但含未知键 S。
        assertNull(CoverColorMetadata.normalize(
                "V:0.3|M:32C8A0;32C8A0|S:FFFFFF;F8F8F8|B:102030;A0B0C0|L:112233;445566|R:778899;AABBCC"));
        // 多余分隔符导致空段。
        assertNull(CoverColorMetadata.normalize(VALID + "|"));
    }

    @Test
    void wrongVersionOrColorShapeIsRejected() {
        assertNull(CoverColorMetadata.normalize(VALID.replace("V:0.3", "V:0.2")));
        assertNull(CoverColorMetadata.normalize(VALID.replace("V:0.3", "V:0.3.1")));
        assertNull(CoverColorMetadata.normalize(VALID.replace("M:32C8A0;32C8A0", "M:32C8A0")));
        assertNull(CoverColorMetadata.normalize(VALID.replace("M:32C8A0;32C8A0", "M:32C8A;32C8A0")));
        assertNull(CoverColorMetadata.normalize(VALID.replace("M:32C8A0;32C8A0", "M:32C8A00;32C8A0")));
        assertNull(CoverColorMetadata.normalize(VALID.replace("M:32C8A0;32C8A0", "M:32C8G0;32C8A0")));
    }

    @Test
    void controlCharactersAndWhitespaceAreRejected() {
        assertNull(CoverColorMetadata.normalize(VALID + "\n"));
        assertNull(CoverColorMetadata.normalize(" " + VALID));
        assertNull(CoverColorMetadata.normalize("V:0.3|M:32C8A0;32C8 A0|T:FFFFFF;F8F8F8"
                + "|B:102030;A0B0C0|L:112233;445566|R:778899;AABBCC"));
        assertNull(CoverColorMetadata.normalize("V:0.3|M:32C8A0;32C8A0\t|T:FFFFFF;F8F8F8"
                + "|B:102030;A0B0C0|L:112233;445566|R:778899;AABBCC"));
    }
}

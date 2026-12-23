// @vitest-environment node
import { describe, expect, it } from "vitest";
import { classifyFileExt } from "../index";

describe("classifyFileExt", () => {
  it("classifies common desktop extensions accurately", () => {
    expect(classifyFileExt("photo.avif")).toBe("image");
    expect(classifyFileExt("contract.pdf")).toBe("pdf");
    expect(classifyFileExt("report.xlsx")).toBe("office");
    expect(classifyFileExt("demo.mkv")).toBe("video");
    expect(classifyFileExt("meeting.flac")).toBe("audio");
    expect(classifyFileExt("backup.7z")).toBe("archive");
  });
});

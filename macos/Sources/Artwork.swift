import Cocoa

func statusBarBrandImage() -> NSImage {
    let image = Bundle.main.url(forResource: "bifrost-template", withExtension: "png")
        .flatMap { NSImage(contentsOf: $0) } ?? NSImage(size: NSSize(width: 18, height: 18))
    image.size = NSSize(width: 18, height: 18)
    image.isTemplate = true
    image.accessibilityDescription = "Bifröst"
    return image
}

func visibleArtworkBounds(_ source: NSImage) -> NSRect? {
    guard let data = source.tiffRepresentation,
          let bitmap = NSBitmapImageRep(data: data),
          bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0 else { return nil }
    var minX = bitmap.pixelsWide, minY = bitmap.pixelsHigh, maxX = -1, maxY = -1
    for y in 0..<bitmap.pixelsHigh {
        for x in 0..<bitmap.pixelsWide {
            if (bitmap.colorAt(x: x, y: y)?.alphaComponent ?? 0) < 0.05 { continue }
            minX = min(minX, x); minY = min(minY, y)
            maxX = max(maxX, x); maxY = max(maxY, y)
        }
    }
    guard maxX >= minX, maxY >= minY else { return nil }
    let sx = source.size.width / CGFloat(bitmap.pixelsWide)
    let sy = source.size.height / CGFloat(bitmap.pixelsHigh)
    return NSRect(x: CGFloat(minX) * sx, y: CGFloat(minY) * sy,
                  width: CGFloat(maxX - minX + 1) * sx,
                  height: CGFloat(maxY - minY + 1) * sy)
}

var bundledMenuArtworkSources: [String: (source: NSImage, crop: NSRect)] = [:]
func bundledMenuArtwork(_ name: String, opacity: CGFloat = 1) -> NSImage? {
    let artwork: (source: NSImage, crop: NSRect)
    if let cached = bundledMenuArtworkSources[name] {
        artwork = cached
    } else {
        guard let url = Bundle.main.url(forResource: name, withExtension: "png"),
              let source = NSImage(contentsOf: url), source.size.width > 0, source.size.height > 0 else { return nil }
        artwork = (source, visibleArtworkBounds(source) ?? NSRect(origin: .zero, size: source.size))
        bundledMenuArtworkSources[name] = artwork
    }
    let source = artwork.source, crop = artwork.crop
    let logicalSize: CGFloat = name == "grok" ? 18 : 16
    let image = NSImage(size: NSSize(width: logicalSize, height: logicalSize), flipped: false) { box in
        let scale = min(box.width / crop.width, box.height / crop.height)
        let size = NSSize(width: crop.width * scale, height: crop.height * scale)
        let target = NSRect(x: box.midX - size.width / 2, y: box.midY - size.height / 2,
                            width: size.width, height: size.height)
        source.draw(in: target, from: crop, operation: .sourceOver, fraction: opacity,
                    respectFlipped: false, hints: [.interpolation: NSImageInterpolation.high])
        return true
    }
    image.isTemplate = true
    return image
}

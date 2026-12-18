package graphics

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"
)

type spriteImageResource struct {
	request SpriteResourceRequest
	bounds  image.Rectangle
}

// ResourceImages returns the currently published allocation roots. Animation
// frames are independent images; renderer-created SubImages are only views and
// belong to the renderer's alias index. This never triggers a load.
func (sm *SpriteManager) ResourceImages(request SpriteResourceRequest) []*ebiten.Image {
	if sm == nil {
		return nil
	}
	if request.AnimationType == "" {
		if img := sm.sprites[request.Name]; img != nil {
			return []*ebiten.Image{img}
		}
		return nil
	}
	if animation := sm.animations[animationKey(request.Name, request.AnimationType)]; animation != nil {
		return append([]*ebiten.Image(nil), animation.Frames...)
	}
	return nil
}

func (sm *SpriteManager) indexResource(request SpriteResourceRequest, frames []image.Rectangle) {
	if sm.imageResources == nil {
		sm.imageResources = make(map[*ebiten.Image]spriteImageResource)
	}
	for i, img := range sm.ResourceImages(request) {
		if _, indexed := sm.imageResources[img]; indexed || img == nil {
			continue
		}
		entry := spriteImageResource{request: request}
		if request.AnimationType == "" {
			entry.bounds = sm.visibleFrameBounds[request.Name].bounds
		} else if i < len(frames) {
			entry.bounds = frames[i]
		}
		sm.imageResources[img] = entry
	}
}

// DetachResource removes cache and origin references without releasing GPU
// allocations. The renderer's resource registry uses it when aliases may share
// allocation ownership; EvictResource retains its standalone release contract.
func (sm *SpriteManager) DetachResource(name, animationType string) []*ebiten.Image {
	request := SpriteResourceRequest{Name: name, AnimationType: animationType}
	images := sm.ResourceImages(request)
	if sm == nil {
		return nil
	}
	delete(sm.failedResources, request)
	indexedName := name
	if animationType != "" {
		indexedName += "_" + animationType
	}
	// Negative metadata must be retryable after an explicit invalidation too.
	if entry, ok := sm.visibleFrameBounds[indexedName]; ok && !entry.known {
		delete(sm.visibleFrameBounds, indexedName)
	}
	// Pixel masks have the same residency as their render source. Reloading
	// rebuilds them during CPU preparation before publishing the new frames.
	delete(sm.alphaMasks, indexedName)
	if animationType == "" {
		delete(sm.sprites, name)
	} else {
		key := animationKey(name, animationType)
		delete(sm.animations, key)
		delete(sm.animationMissing, key)
	}
	for _, img := range images {
		if sm.imageResources[img].request == request {
			delete(sm.imageResources, img)
		}
	}
	return images
}

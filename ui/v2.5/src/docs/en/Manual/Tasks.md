# Tasks

This page allows you to direct the stash server to perform a variety of tasks.

## Scanning

The scan function walks through the stash directories you have configured for new and moved files. 

Stash currently identifies files by performing a quick file hash. This means that if the file is renamed for moved elsewhere within your configured stash directories, then the scan will detect this and update its database accordingly.

Stash currently ignores duplicate files. If two files contain identical content, only the first one it comes across is used.

Library directories marked as **May be offline** (see [Configuration](/help/Configuration.md)) are skipped while they are missing, empty or unreadable. Files in an offline directory are also never treated as having been moved elsewhere.

### Ignoring files with `.stashignore`

You can create `.stashignore` files to exclude specific files or directories from being scanned. These files use gitignore-style pattern matching syntax.

Place a `.stashignore` file in any directory within your library. The patterns in that file will apply to all files and subdirectories within that directory. You can have multiple `.stashignore` files at different levels of your directory hierarchy - patterns from parent directories cascade down to child directories.

`.stashignore` files are not read inside zip files.

**Supported patterns:**

| Pattern | Description |
|---------|-------------|
| `filename.mp4` | Ignore a specific file. |
| `*.tmp` | Ignore all files with a specific extension. |
| `temp/` | Ignore a directory and all its contents. |
| `**/cache/` | Ignore directories named "cache" at any level. |
| `!important.mp4` | Negation - do not ignore this file even if it matches a previous pattern. |
| `# comment` | Lines starting with # are comments. |
| `\#filename` | Use backslash to match a literal # character. |

**Example `.stashignore` file:**

```
# Ignore temporary files
*.tmp
*.log

# Ignore specific directories
temp/
.thumbnails/

# But keep this specific file
!important.tmp
```

The scan task accepts the following options:

| Option | Description |
|--------|-------------|
| Generate scene covers | Generates scene covers for video files. |
| Generate previews | Generates video previews (mp4) which play when hovering over a scene. |
| Generate animated image previews | *Accessible in Advanced mode* - Also generate animated (webp) previews, only required when Scene/Marker Wall Preview type is set to Animated image. When browsing they use less CPU than the video previews, but are generated in addition to them and are larger files.|
| Generate scrubber sprites | The set of images displayed below the video player for easy navigation. |
| Generate video perceptual hashes | Generates perceptual hashes for scene deduplication and identification. |
| Generate thumbnails for images | Generates thumbnails for image files. | 
| Generate image perceptual hashes | Generates perceptual hashes for image deduplication and identification. |
| Generate previews for image clips | Generates a gif/looping video as thumbnail for image clips/gifs. |
| Rescan files | By default, Stash will only rescan existing files if the file's modified date has been updated since its previous scan. Stash will rescan files in the path when this option is enabled, regardless of the file modification time. Only required if Stash needs to recalculate video/image metadata, or to rescan gallery zips. |

## Auto tagging

See the [Auto tagging](/help/AutoTagging.md) page.

## Scene filename parser

See the [Scene filename parser](/help/SceneFilenameParser.md) page.

## Generated content

The generated content provides the following:

* Scene covers - screenshot of the scene used as the cover image
* Video or image previews that are played when mousing over the scene card
* Video Perceptual hashes - helps match against StashDB, and feeds the duplicate finder
* Sprites (scene stills for parts of each scene) that are shown in the scene scrubber
* Marker video previews that are shown in the markers page
* Transcoded versions of scenes. See below
* Image thumbnails of galleries
* Image Perceptual hashes - can be used for identification and deduplication

The generate task accepts the following options:

| Option | Description |
|--------|-------------|
| Scene covers | Generates scene covers for video files. |
| Previews | Generates video previews (mp4) which play when hovering over a scene. |
| Animated image previews | *Accessible in Advanced mode* - Generates animated previews (webp). Only required if the Preview type is set to Animated image. Requires Generate previews to be enabled. |
| Scene scrubber sprites | The set of images displayed below the video player for easy navigation. |
| Marker previews | Generates video previews (mp4) which begin at the marker timecode. Markers with an explicit end time run for that interval (optionally capped by the `Max marker preview duration` setting); markers without one use the `Default marker preview duration` setting (20 seconds by default). Both are configurable under `Settings → System → Preview Generation`. |
| Marker animated image previews | *Accessible in Advanced mode* - Also generate animated (webp) previews, only required when Scene/Marker Wall Preview type is set to Animated image. When browsing they use less CPU than the video previews, but are generated in addition to them and are larger files. |
| Marker screenshots | Generates static JPG images for markers. Only required if Preview type is set to Static image. Requires marker previews to be enabled. | 
| Transcodes | *Accessible in Advanced mode* - MP4 conversions of unsupported video formats. Allows direct streaming instead of live transcoding. |
| Video perceptual hashes | Generates perceptual hashes for scene deduplication and identification. |
| Generate heatmaps and speeds for interactive scenes | Generates heatmaps and speeds for interactive scenes. |
| Image clip previews | Generates a gif/looping video as thumbnail for image clips/gifs. |
| Image thumbnails | Generates thumbnails for image files. |
| Image perceptual hashes | Generates perceptual hashes for image deduplication and identification. |
| Overwrite existing files | By default, where a generated file exists, it is not regenerated. When this flag is enabled, then the generated files are regenerated. |

### Transcodes

Web browsers support a limited number of video and audio codecs and containers. Stash will directly stream video files where the browser supports the codecs and container. Originally, stash did not support viewing scene videos where the browser did not support the codecs/container, and generating transcodes was a way of viewing these files.

Stash has since implemented live transcoding, so transcodes are essentially unnecessary now. Further, transcodes use up a significant amount of disk space and are not guaranteed to be lossless.

By default, transcodes are generated for any video not encoded with `h264`. If your devices can play other codecs natively, add them to **Codecs that skip transcoding** in the Transcoding section of the System settings. Add one codec name per entry as reported by ffprobe, for example `h264, hevc, av1`. The list replaces the default, so include `h264` if you still want it skipped. Files in MKV containers are always transcoded, since not all browsers (notably Safari) can play MKV.

### Image gallery thumbnails

These are generated when the gallery is first viewed, so generating them beforehand is not necessary.

## Verify files

This task will walk through your configured media directories and mark files and folders in the database that can no longer be found in the filesystem. It can optionally remove these missing files and their associated metadata objects (e.g., scenes, images, and galleries) and generated files from the database.

Files in library directories marked as **May be offline** are left untouched while the directory is missing, empty or unreadable: they are not marked as missing or removed, and existing missing marks are not cleared. The directory is checked again before each file or folder is marked as missing, so a directory that goes offline during the task is detected.

Files marked as missing may be removed by the Purge missing task. Files and folders can have their missing status cleared by running the scan task, assuming the scan task finds the file or folder in the filesystem.

## Purge missing

This task will remove files and folders marked as missing from the database, along with their associated metadata objects (e.g., scenes, images, and galleries) and generated files.

## Exporting and importing

The import and export tasks read and write JSON files to the configured metadata directory. Import from file will merge your database with a file.

> **⚠️ Note:** The full import task wipes the current database completely before importing.

See the [JSON Specification](/help/JSONSpec.md) page for details on the exported JSON format.

## Backing up

The backup task creates a backup of the stash database and (optionally) blob files. The backup can either be downloaded or output into the backup directory (under `Settings > Paths`) or the database directory if the backup directory is not configured.

For a full backup, the database file and all blob files must be copied. The backup is stored as a zip file, with the database file at the root of the zip and the blob files in a `blobs` directory.

> **⚠️ Note:** generated files are not included in the backup, so these will need to be regenerated when restoring with an empty system from backup.

For database-only backups, only the database file is copied into the destination. This is useful for quick backups before performing risky operations, or for users who do not use filesystem blob storage.

## Restoring from backup

Restoring from backup is currently a manual process. The database backup zip file must be unzipped, and the database file and blob files (if applicable) copied into the database and blob directories respectively. Stash should then be restarted to load the restored database.

> **⚠️ Note:** the filename for a database-only backup is not the same as the original database file, so the database file from the backup must be renamed to match the original database filename before copying it into the database directory. The original database filename can be found in `Settings > Paths > Database path`.

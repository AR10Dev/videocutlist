# Make a clip and troubleshoot common problems

Start with the [local setup](../README.md) or connect to your server. Edits describe which parts of a video to export. They do not modify the original.

## Make a clip

1. Select a video in the media library. Play it or seek on the timeline. Choose **Set in** (`I`) at the beginning of the part you want, then **Set out** (`O`) at its end.
2. Select the cut in **Cuts** to adjust its times or label. Drag an edge on the timeline to trim, or drag the middle to move the whole range. Hold `Shift` to ignore snapping. Press `Escape` to cancel a drag.
3. Repeat for more cuts. To change their **export order** without changing times, use the grips or move buttons in **Cuts**. Exclude a cut to skip it without deleting it. Press `R` to preview the included cuts in order.
4. Save the project and check that the status reads **Saved**. A saved project is an edit list, not a copy of your media.
5. Open **Export**. Review the selected videos, destination and output count. For a single clip assembled from several cuts, choose **Export options → One file per video** and **Included cuts**. **Gaps between cuts** instead exports the portions outside included ranges in time order.
6. Choose **Create clips**. Follow progress in **Queue**. Download completed browser outputs before they expire. For a server destination, look in the configured output directory.

**Fast copy or Precise encode?** Fast copy avoids re-encoding when possible. A cut between keyframes can include extra frames or start earlier than expected. Choose **Precise encode** when the boundary matters. Allow extra time and disk space for re-encoding. Check the first and last frames and listen across joins before discarding any working files.

## If something goes wrong

- **Another client saved the project:** keep the tab open. Choose **Save local work as new project** to keep both versions. **Reload remote project** replaces your local edit with the server copy. Compare the copies before continuing.
- **Project missing or save failed:** check that you are connected to the original server and database. Restore connectivity or free disk space on the server, then choose **Retry save**. If the database changed, see [where projects are stored](../README.md#quick-start-local-source). If local recovery fails, do not close the tab or clear site data before saving.
- **A video is missing:** clear **Filter loaded files**. It only searches loaded entries. Open the folder and load more results. Check **Settings → Media library** for unavailable roots. Have the operator restore the same alias, path and read access, then choose **Rescan library**.
- **Preview unavailable:** playback needs a browser with Media Source Extensions and H.264/AAC support. Try another browser, or seek on the timeline and set markers manually. If all clients fail, check server FFmpeg/FFprobe availability and cache space.
- **Create clips unavailable:** check the messages in **Export**. Include at least one cut per selected video for **Included cuts**, choose an available destination and wait for checks to finish. If the source changed, rescan and verify times against that video before trying again.
- **Download will not start:** use HTTPS or localhost and allow service workers for the site. Behind a proxy, check that the app, download worker and media routes are served correctly. Do not put an access token in the URL.

If you need help, record the time, action, browser, server version and error message, including the request ID if available. Remove tokens, private filenames and other sensitive data before sharing logs.

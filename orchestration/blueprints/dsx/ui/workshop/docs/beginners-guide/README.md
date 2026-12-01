# DSX Simulation Lab / Beginner's Guide

[Read the updated PDF](output/pdf/dsx-simulation-lab-beginners-guide-20261024.pdf) or [open the searchable HTML companion](output/tutorial/dsx-simulation-lab-beginners-guide.html).

The October 24, 2026 revision has 77 pages and 57 chapters. New material starts on page 51 and covers all five Day 2 topology workflows, networking definitions, address assignment, six diagrams, backend limitations, read-only API examples and release-qualified routing changes. The original networking primer and report-pinned vmctl walkthrough are retained.

The companion technical report and request collection are included so the guide's relative links work. They retain their October 22 source baseline. The new Day 2 material uses the workshop's separately identified API pin; neither is a live deployment report. Request collection credentials are placeholders.

## Editable source

The source is in `source/`; `day2-course-source.json` captures the course text and read routes used for this edition. The PDF and HTML are generated together. On macOS, install ReportLab and use the existing Arial system fonts:

```sh
python3 -m pip install reportlab
python3 source/build_beginners_guide.py
```

The builder resolves inputs relative to this directory. The original guide remains under its existing local workshop output location. No Drive upload of the guide is part of the video-replacement request.

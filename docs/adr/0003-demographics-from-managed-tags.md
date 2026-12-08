# 0003. Demographics come from the managed Luma tags

Status: Accepted

## Context
Registration answers aren't normalized: programme names changed over time, and the Python
`luma-member-tagging` sync already maps answers to tags (`Field:`, `University:`, `Graduation:`,
`Gender:`, `Interest:`, and `Profile: Missing registration data` for members with no usable answers).
luma-service returns each member's tags.

## Decision
`internal/demographics` counts members per managed tag value (`SummarizeTags`) and classifies nothing
itself: no programme taxonomy here. A member counts once per value; every percentage is of all approved
Community members. Coverage is reported beside the counts: members with managed tags, with demographic
tags, with the missing-data tag, and with none (not yet synced, which is not missing data). Other tags
(e.g. `Event Submitter`) are ignored. `/api/community/demographics` gains a `normalized` block; the
answer-based `questions` stay as they were.

## Consequences
The numbers are only as fresh as the last tag sync, which is why coverage is shown. Tag values are
passed through, so a renamed tag shows up as a new value. A category value nobody carries doesn't appear:
listing every defined value needs luma-service's tag catalog.

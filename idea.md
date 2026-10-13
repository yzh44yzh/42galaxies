## Idea

Cli tool to generate video animation for music track. It accept midi or audio file as input and produces video file as output. Video should be perfectly in sync with music.


## Proof of Concept

Accept midi file and process midi-events. 

On `NoteOn` event draw a circle, random position, radius correspond to velocity, color correspond to note number. Circle grow until `NoteOff` event and then slowly dissappear (by insreasing transparency) in sync with tempo.

So a sequence of notes produces a bunch of cirles scattered over the screen.


## Improving

More complex animation, different shapes, maybe 3D animation.

Accept midi files with several channels and voices. Draw different type of animation for each channel.

Recognize music entities: intervals, chords, harmony. Make animation figures and moves according to them.

Accept also audio files.

Accept midi and audio in real time and draw real time animation.


## Tech Stack

- Golang
- some Golang lib for 2D animation (need to choose)
- ffmpeg as cli tool or as a set of libraries


## Video parameters

- h265 or h264 video codec
- no audio 
- mp4 container
- 2560 x 1440 resolution
- 60 fpx


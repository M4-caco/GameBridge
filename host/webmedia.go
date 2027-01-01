package main

import (
	"encoding/binary"
	"errors"
	"regexp"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// The game's picture (H.264) and sound (Opus) go to the phone exactly as the streaming service made them.

const playoutDelay = "http://www.webrtc.org/experiments/rtp-hdrext/playout-delay" // "show it now", in every packet

func mediaEngine() (*webrtc.MediaEngine, error) {
	m := &webrtc.MediaEngine{}
	fb := []webrtc.RTCPFeedback{{Type: "ccm", Parameter: "fir"}, {Type: "nack"}, {Type: "nack", Parameter: "pli"}}
	for pt, profile := range map[webrtc.PayloadType]string{102: "640c1f", 104: "42e01f"} {
		if err := m.RegisterCodec(webrtc.RTPCodecParameters{PayloadType: pt, RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=" + profile, RTCPFeedback: fb}}, webrtc.RTPCodecTypeVideo); err != nil {
			return nil, err
		}
	}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{PayloadType: 111, RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2,
		SDPFmtpLine: "minptime=5;useinbandfec=1;stereo=1"}}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, err
	}
	return m, m.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: playoutDelay}, webrtc.RTPCodecTypeVideo)
}

var pwdLine, fpLine = regexp.MustCompile(`(?m)^a=ice-pwd:.*?\r?$`), regexp.MustCompile(`(?m)^a=fingerprint:.*?\r?$`)

// addMedia adds picture and sound to the connection the phone already has: its offer comes over the control channel.
func (s *webSession) addMedia(offer string) error {
	if s.video != nil {
		return errors.New("vídeo já preparado")
	}
	video, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264}, "v", "pro2sir")
	if err != nil {
		return err
	}
	audio, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus}, "a", "pro2sir")
	if err != nil {
		return err
	}
	if !s.away { // same phone, same connection: keep what answer invented for it
		offer = fpLine.ReplaceAllString(pwdLine.ReplaceAllString(offer, "a=ice-pwd:"+fakePwd+"\r"), "a=fingerprint:sha-256 "+fakeFP+"\r")
	}
	if err := s.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		return err
	}
	if s.vsender, err = s.pc.AddTrack(video); err != nil {
		return err
	}
	asender, err := s.pc.AddTrack(audio)
	if err != nil {
		return err
	}
	a, err := s.pc.CreateAnswer(nil)
	if err != nil {
		return err
	}
	if err := s.pc.SetLocalDescription(a); err != nil {
		return err
	}
	s.video, s.audio = video, audio
	go s.feedback()
	go func() { // drained so the reports work
		for b := make([]byte, 1500); ; {
			if _, _, err := asender.Read(b); err != nil {
				return
			}
		}
	}()
	s.send(map[string]any{"t": "sdp", "sdp": a.SDP})
	return nil
}

// feedback asks the service for a whole picture when the phone lost too much to go on.
func (s *webSession) feedback() {
	last := time.Time{}
	for {
		pkts, _, err := s.vsender.ReadRTCP()
		if err != nil {
			return
		}
		for _, p := range pkts {
			switch p.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				s.mu.Lock()
				st := s.stream
				s.mu.Unlock()
				if st != nil && time.Since(last) > 150*time.Millisecond {
					last = time.Now()
					st.NeedKeyframe()
				}
			}
		}
	}
}

// videoWriter cuts pictures into packets for this phone.
func (s *webSession) videoWriter() func(picture []byte, timestamp uint32) {
	ext := uint8(0)
	for _, h := range s.vsender.GetParameters().HeaderExtensions {
		if h.URI == playoutDelay {
			ext = uint8(h.ID)
		}
	}
	p := s.packets
	return func(picture []byte, ts uint32) {
		for i, k := range p.Packetize(picture, 0) {
			if i > 0 && i%32 == 0 { // a whole picture is hundreds of packets: all at once they overflow the Wi-Fi's queue and get lost
				time.Sleep(time.Millisecond)
			}
			k.Timestamp = ts
			if ext != 0 {
				k.SetExtension(ext, []byte{0, 0, 0}) // min 0 ms, max 0 ms
			}
			s.video.WriteRTP(k)
		}
	}
}

func newPacketizer() rtp.Packetizer {
	return rtp.NewPacketizer(1180, 0, 0, &codecs.H264Payloader{}, rtp.NewRandomSequencer(), 90000)
}

func (s *webSession) writeAudio(opus []byte, length time.Duration) {
	s.audio.WriteSample(media.Sample{Data: opus, Duration: length})
}

// pad is one controller, with the buttons in the browser's standard order.
type pad struct {
	Index          int
	Buttons        uint32
	LT, RT         uint8
	LX, LY, RX, RY int16
}

type padState struct {
	Seq  uint16
	Pads []pad
}

const padBytes = 15

// parsePad reads: sequence (2 bytes), then 15 bytes for each controller connected to the phone.
func parsePad(b []byte) (p padState, ok bool) {
	if len(b) < 2 || (len(b)-2)%padBytes != 0 || (len(b)-2)/padBytes > 4 {
		return p, false
	}
	p.Seq = binary.BigEndian.Uint16(b)
	for b = b[2:]; len(b) > 0; b = b[padBytes:] {
		i16 := func(at int) int16 { return int16(binary.BigEndian.Uint16(b[at:])) }
		if b[0] > 3 {
			return p, false
		}
		p.Pads = append(p.Pads, pad{int(b[0]), binary.BigEndian.Uint32(b[1:]), b[5], b[6], i16(7), i16(9), i16(11), i16(13)})
	}
	return p, true
}

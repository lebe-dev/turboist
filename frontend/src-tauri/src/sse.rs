/// Frames SSE blocks before decoding UTF-8. HTTP chunks can end anywhere,
/// including in a code point or between the two bytes of CRLF.
#[derive(Default)]
pub struct SseBlocks {
    block: Vec<u8>,
    line_has_data: bool,
    skip_lf: bool,
}

impl SseBlocks {
    pub fn push(&mut self, chunk: &[u8], mut emit: impl FnMut(&str)) {
        for &byte in chunk {
            if std::mem::take(&mut self.skip_lf) && byte == b'\n' {
                continue;
            }
            if matches!(byte, b'\r' | b'\n') {
                self.skip_lf = byte == b'\r';
                if std::mem::take(&mut self.line_has_data) {
                    self.block.push(b'\n');
                } else if !self.block.is_empty() {
                    emit(&String::from_utf8_lossy(&self.block));
                    self.block.clear();
                }
            } else {
                self.line_has_data = true;
                self.block.push(byte);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn frames_every_line_ending_and_decodes_split_utf8() {
        let stream = ": heartbeat\r\n\r\nevent: task\rdata: café\r\rdata: next\n\ndata: incomplete";
        for split in 0..=stream.len() {
            let bytes = stream.as_bytes();
            let mut blocks = SseBlocks::default();
            let mut received = Vec::new();
            for chunk in [&bytes[..split], &bytes[split..]] {
                blocks.push(chunk, |block| received.push(block.to_string()));
            }
            assert_eq!(
                received,
                [": heartbeat\n", "event: task\ndata: café\n", "data: next\n"]
            );
        }
    }
}

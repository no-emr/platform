# Examples: voice notes

## Example 5.A

**Input (ASR Transcript):**
```
um so I've been having this pain in my chest for about three days now it's like a pressure feeling especially when I walk up stairs or do anything strenuous it goes away when I rest my wife made me call because she's worried it might be my heart I do take the lisinopril and the metformin every day like I'm supposed to but I forgot to take my statin for the past week because I ran out and the pharmacy didn't have it oh and I've been more tired than usual and my ankles have been a little swollen at night I check my blood sugar and it's been running around one fifty one sixty in the mornings
```

**Output:**
```json
{
  "extraction_id": "voice-2026-01-03-001",
  "source_type": "voice_note",
  "extraction_timestamp": "2026-01-03T16:00:00Z",
  "facts": [
    {
      "id": "acn_sym_001",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "this pain in my chest for about three days now it's like a pressure feeling especially when I walk up stairs",
      "assertion": "present",
      "data": {
        "symptom_raw": "chest pain/pressure",
        "onset": "3 days ago",
        "quality": "pressure",
        "location": "chest",
        "timing": "with exertion, climbing stairs",
        "aggravating_factors": "walking upstairs, strenuous activity",
        "relieving_factors": "rest",
        "severity_description": "concerning enough to call"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_CHEST_PAIN",
        "SYMPTOM_DYSPNEA_EXERTIONAL",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_ACUTE",
        "TEMP_CURRENT",
        "SEV_MODERATE"
      ],
      "confidence": 0.92
    },
    {
      "id": "acn_sym_002",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "more tired than usual",
      "assertion": "present",
      "data": {
        "symptom_raw": "fatigue",
        "onset": "recent, unspecified",
        "severity_description": "more than usual"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_FATIGUE",
        "ORGAN_GENERAL",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_RECENT"
      ],
      "confidence": 0.88
    },
    {
      "id": "acn_sym_003",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "ankles have been a little swollen at night",
      "assertion": "present",
      "data": {
        "symptom_raw": "ankle swelling/edema",
        "location": "ankles",
        "timing": "at night",
        "severity_description": "a little swollen"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_EDEMA",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ASSERT_PRESENT",
        "TEMP_RECENT",
        "SEV_MILD"
      ],
      "confidence": 0.9
    },
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "I do take the lisinopril... every day like I'm supposed to",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Lisinopril",
        "drug_name_inn": "lisinopril",
        "compliance": "adherent",
        "frequency": "daily"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ACE_INHIBITOR",
        "MEDCLASS_ANTIHYPERTENSIVE",
        "ORGAN_CARDIAC",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "the metformin every day like I'm supposed to",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "Metformin",
        "drug_name_inn": "metformin",
        "compliance": "adherent",
        "frequency": "daily"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_BIGUANIDE",
        "MEDCLASS_ANTIDIABETIC_ORAL",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.95
    },
    {
      "id": "acn_med_003",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "forgot to take my statin for the past week because I ran out",
      "assertion": "present",
      "status": "stopped",
      "data": {
        "drug_name_raw": "statin",
        "drug_class": "statin",
        "compliance": "non-adherent",
        "non_adherence_reason": "ran out, pharmacy didn't have it",
        "non_adherence_duration": "1 week"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_STATIN",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_PAST"
      ],
      "confidence": 0.9
    },
    {
      "id": "acn_obs_001",
      "fact_type": "FACT_OBSERVATION",
      "raw_name": "blood sugar... running around one fifty one sixty in the mornings",
      "assertion": "present",
      "data": {
        "observation_type": "home_glucose_monitoring",
        "value_range": "150-160",
        "timing": "fasting/morning",
        "interpretation": "elevated"
      },
      "tags": [
        "FACT_OBSERVATION",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE",
        "COND_DIABETES",
        "TEMP_CURRENT"
      ],
      "confidence": 0.88
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Implied diabetes from metformin use and blood sugar monitoring",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "diabetes",
        "status": "active",
        "evidence": "taking metformin, monitoring blood sugar"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DIABETES",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.92
    },
    {
      "id": "acn_cond_002",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Implied hypertension from lisinopril use",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "hypertension",
        "status": "active",
        "evidence": "taking lisinopril"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_HYPERTENSION",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.88
    }
  ],
  "text_chunks": [
    {
      "raw_text": "Patient reporting exertional chest pressure for 3 days, relieved by rest. Associated symptoms include fatigue and ankle swelling at night. Constellation of symptoms concerning for possible cardiac etiology. Wife prompted seeking care due to concern.",
      "tags": [
        "SYMPTOM_CHEST_PAIN",
        "SYMPTOM_FATIGUE",
        "SYMPTOM_EDEMA",
        "ORGAN_CARDIAC"
      ],
      "chunk_type": "narrative"
    },
    {
      "raw_text": "I do take the lisinopril and the metformin every day like I'm supposed to but I forgot to take my statin for the past week because I ran out and the pharmacy didn't have it oh and I've been more tired than usual and my ankles have been a little swollen at night I check my blood sugar and it's been running around one fifty one sixty in the mornings",
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_STATIN",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE"
      ],
      "chunk_type": "narrative"
    }
  ],
  "extraction_notes": "Voice note describing concerning cardiac symptoms (exertional chest pressure with associated fatigue and edema) in patient with diabetes and hypertension. Statin non-adherence noted. Symptom constellation warrants urgent cardiac evaluation. ASR quality appears good with minor disfluencies."
}
```

## Example 4.1: Patient Voice Message

**Raw Input (ASR Transcript):**
```
"Hi, this is John calling about my medications. I've been taking that 
metforman for my sugar, you know, the diabetes pill, and I think it's 
giving me stomach problems. I've had diarrhea for the past three days 
and some nausea. Also, my blood pressure medicine - the one that starts 
with L, I think it's lisinopril - I ran out about a week ago and haven't 
been able to get the refill. My blood pressure at the pharmacy machine 
yesterday was 160 over 95, which seems high to me. I'm also having some 
swelling in my ankles that's been getting worse. Can someone call me back 
to talk about this? My number is 555-1234. Thank you."
```

**Expected Extraction:**
```json
{
  "facts": [
    {
      "id": "acn_med_001",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "metforman for my sugar, the diabetes pill",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "metforman",
        "drug_name_inn": "metformin",
        "drug_name_corrected": "metformin",
        "asr_correction": true,
        "indication": "diabetes",
        "status": "taking",
        "issue": "suspected side effect"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIDIABETIC_ORAL",
        "MEDCLASS_BIGUANIDE",
        "ORGAN_ENDOCRINE",
        "ORGAN_GI",
        "ASSERT_PRESENT",
        "TEMP_CURRENT"
      ],
      "confidence": 0.88,
      "links": [
        {
          "target": "acn_cond_001",
          "relationship": "indicated_for",
          "rationale": "indication stated: diabetes"
        }
      ]
    },
    {
      "id": "acn_med_002",
      "fact_type": "FACT_MEDICATION",
      "raw_name": "lisinopril - ran out about a week ago",
      "assertion": "present",
      "status": "active",
      "data": {
        "drug_name_raw": "lisinopril",
        "drug_name_inn": "lisinopril",
        "status": "non-compliant",
        "reason": "ran out",
        "duration_missed": "1 week"
      },
      "tags": [
        "FACT_MEDICATION",
        "MEDCLASS_ANTIHYPERTENSIVE",
        "MEDCLASS_ACE_INHIBITOR",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_PAST"
      ],
      "confidence": 0.85
    },
    {
      "id": "acn_sym_001",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "diarrhea for the past three days",
      "assertion": "present",
      "data": {
        "symptom_raw": "diarrhea",
        "present": true,
        "duration": "3 days",
        "possible_cause": "metformin"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_DIARRHEA",
        "ORGAN_GI",
        "ASSERT_PRESENT",
        "TEMP_CURRENT",
        "TEMP_RECENT"
      ],
      "confidence": 0.92
    },
    {
      "id": "acn_sym_002",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "some nausea",
      "assertion": "present",
      "data": {
        "symptom_raw": "nausea",
        "present": true,
        "severity": "mild"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_NAUSEA_VOMITING",
        "ORGAN_GI",
        "ASSERT_PRESENT",
        "TEMP_CURRENT",
        "SEV_MILD"
      ],
      "confidence": 0.9
    },
    {
      "id": "acn_sym_003",
      "fact_type": "FACT_SYMPTOM",
      "raw_name": "swelling in my ankles that's been getting worse",
      "assertion": "present",
      "data": {
        "symptom_raw": "ankle swelling",
        "present": true,
        "location": "ankles",
        "trend": "worsening"
      },
      "tags": [
        "FACT_SYMPTOM",
        "SYMPTOM_EDEMA",
        "ORGAN_VASCULAR",
        "ORGAN_CARDIAC",
        "ASSERT_PRESENT",
        "TEMP_CURRENT",
        "TEMP_PROGRESSIVE"
      ],
      "confidence": 0.9
    },
    {
      "id": "acn_vital_001",
      "fact_type": "FACT_VITAL",
      "raw_name": "blood pressure at pharmacy was 160 over 95",
      "assertion": "present",
      "data": {
        "vital_type": "blood_pressure",
        "systolic": 160,
        "diastolic": 95,
        "location": "pharmacy",
        "date": "yesterday",
        "interpretation": "elevated"
      },
      "tags": [
        "FACT_VITAL",
        "VITAL_BP",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "TEMP_RECENT"
      ],
      "confidence": 0.85
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "diabetes (implied from metformin use)",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "diabetes",
        "evidence": "on metformin",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_DIABETES",
        "ORGAN_ENDOCRINE",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.75
    }
  ]
}
```
